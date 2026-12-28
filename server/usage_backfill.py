"""Backfill the annual usage report with data that predates the online range.

The script is a dry run by default. Pass --apply to commit the rows through the
admin-only /api/usage/backfill endpoint on the main node.
"""

import argparse
import datetime as dt
import json
import sqlite3
import urllib.request
from collections import defaultdict
from pathlib import Path
from zoneinfo import ZoneInfo


ROOT = Path(__file__).resolve().parent.parent


def read_env(path):
    values = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        if "=" not in line or line.lstrip().startswith("#"):
            continue
        key, value = line.split("=", 1)
        values[key.strip()] = value.strip().strip('"').strip("'")
    return values


def post(url, token, path, payload):
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Token"] = token
    request = urllib.request.Request(
        url.rstrip("/") + path,
        data=json.dumps(payload, ensure_ascii=False, separators=(",", ":")).encode("utf-8"),
        headers=headers,
    )
    with urllib.request.urlopen(request, timeout=120) as response:
        return json.load(response)


def login(url, env):
    email, password = env.get("ADMIN_EMAIL"), env.get("ADMIN_PASSWORD")
    if not email or not password:
        raise RuntimeError("ADMIN_EMAIL and ADMIN_PASSWORD are required")
    reply = post(url, None, "/api/auth/login", {"identify": {"email": email, "password": password}})
    if not reply.get("success") or not reply.get("data", {}).get("token"):
        raise RuntimeError("admin login failed")
    if not reply["data"].get("is_admin"):
        raise RuntimeError("the configured account is not an administrator")
    return reply["data"]["token"]


def account_rows(url, token):
    rows, page = [], 1
    while True:
        reply = post(url, token, "/api/account/list", {"page": page})
        data = reply.get("data", {})
        batch = data.get("list", [])
        rows.extend(batch)
        if not batch or len(rows) >= int(data.get("total", 0)):
            return rows
        page += 1


def parse_cutoff(value, timezone_name):
    if value.endswith("Z"):
        value = value[:-1] + "+00:00"
    if "T" not in value:
        value += "T00:00:00"
    parsed = dt.datetime.fromisoformat(value)
    if parsed.tzinfo is None:
        parsed = parsed.replace(tzinfo=ZoneInfo(timezone_name))
    return parsed


def collect_rows(db_path, archive_path, cutoff_ms):
    rows = {}
    conflicts = 0
    if archive_path:
        with archive_path.open(encoding="utf-8") as stream:
            for line in stream:
                if not line.strip():
                    continue
                row = json.loads(line)
                if row.get("delete_time") is not None or row.get("granularity") not in ("1d", "60m"):
                    continue
                if int(row.get("bucket_time", 0)) >= cutoff_ms:
                    continue
                normalized = normalize_row(row)
                key = natural_key(normalized)
                if key in rows and rows[key] != normalized:
                    conflicts += 1
                rows[key] = normalized

    db_rows = 0
    if db_path:
        database = sqlite3.connect(db_path.as_uri() + "?mode=ro", uri=True)
        try:
            cursor = database.execute(
                "SELECT account_id, model_alias, provider_id, bucket_time, granularity, "
                "input_tokens, cached_input_tokens, output_tokens, cost, request_count, "
                "duration_ms, ttft_ms, ttft_count FROM usage_bucket "
                "WHERE delete_time IS NULL AND granularity IN ('1d', '60m') AND bucket_time < ?",
                (cutoff_ms,),
            )
            for values in cursor:
                normalized = normalize_tuple(values)
                key = natural_key(normalized)
                if key in rows and rows[key] != normalized:
                    conflicts += 1
                rows[key] = normalized
                db_rows += 1
        finally:
            database.close()
    return rows, conflicts, db_rows


def normalize_row(row):
    return {
        "account_id": str(row["account_id"]),
        "model_alias": str(row["model_alias"]),
        "provider_id": str(row.get("provider_id", "")),
        "bucket_time": int(row["bucket_time"]),
        "granularity": str(row["granularity"]),
        "input_tokens": int(row.get("input_tokens", 0)),
        "cached_input_tokens": int(row.get("cached_input_tokens", 0)),
        "output_tokens": int(row.get("output_tokens", 0)),
        "cost": float(row.get("cost", 0)),
        "request_count": int(row.get("request_count", 0)),
        "duration_ms": int(row.get("duration_ms", 0)),
        "ttft_ms": int(row.get("ttft_ms", 0)),
        "ttft_count": int(row.get("ttft_count", 0)),
    }


def normalize_tuple(values):
    names = (
        "account_id", "model_alias", "provider_id", "bucket_time", "granularity",
        "input_tokens", "cached_input_tokens", "output_tokens", "cost", "request_count",
        "duration_ms", "ttft_ms", "ttft_count",
    )
    return {name: value for name, value in zip(names, values)}


def natural_key(row):
    return row["account_id"], row["model_alias"], row["provider_id"], row["granularity"], row["bucket_time"]


def map_accounts(rows, db_path, online_rows):
    online_by_email = {
        str(item.get("email", "")).strip().lower(): str(item["id"])
        for item in online_rows if item.get("email") and item.get("id")
    }
    local_emails = {}
    if db_path:
        database = sqlite3.connect(db_path.as_uri() + "?mode=ro", uri=True)
        try:
            local_emails = {
                str(account): str(email).strip().lower()
                for account, email in database.execute("SELECT id, email FROM account")
                if email
            }
        finally:
            database.close()

    destinations = {}
    mapped, isolated = set(), set()
    for old_account in {row["account_id"] for row in rows.values()}:
        current = online_by_email.get(local_emails.get(old_account, ""))
        if current:
            destinations[old_account] = current
            mapped.add(old_account)
        else:
            destinations[old_account] = "archive:" + old_account
            isolated.add(old_account)

    result = {}
    collisions = 0
    for row in rows.values():
        row["account_id"] = destinations[row["account_id"]]
        key = natural_key(row)
        if key not in result:
            result[key] = row
            continue
        collisions += 1
        combined = result[key]
        for field in ("input_tokens", "cached_input_tokens", "output_tokens", "cost", "request_count",
                      "duration_ms", "ttft_ms", "ttft_count"):
            combined[field] += row[field]
    return list(result.values()), len(mapped), len(isolated), collisions


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", default="https://ai.ehex.cc")
    parser.add_argument("--env-file", type=Path, default=ROOT / ".env")
    parser.add_argument("--db", type=Path, default=ROOT / "data" / "onekey.db")
    parser.add_argument("--archive", type=Path, default=ROOT / "data" / "usage_bucket.jsonl")
    parser.add_argument("--before", required=True, help="import only rows before this ISO timestamp")
    parser.add_argument("--apply", action="store_true", help="commit instead of requesting a dry run")
    args = parser.parse_args()

    token = login(args.url, read_env(args.env_file))
    report = post(args.url, token, "/api/usage/yearly", {}).get("data")
    if not report or not report.get("timezone"):
        raise RuntimeError("could not read the annual report timezone")
    cutoff = parse_cutoff(args.before, report["timezone"])
    cutoff_ms = int(cutoff.timestamp() * 1000)
    rows_by_key, conflicts, db_rows = collect_rows(args.db, args.archive, cutoff_ms)
    payload_rows, mapped, isolated, mapping_collisions = map_accounts(
        rows_by_key, args.db, account_rows(args.url, token)
    )
    print(json.dumps({
        "mode": "apply" if args.apply else "dry-run", "before": cutoff.isoformat(),
        "current_first_day": report.get("days", [{}])[0].get("date") if report.get("days") else None,
        "archive_and_db_rows": len(rows_by_key), "db_rows": db_rows,
        "source_conflicts_resolved": conflicts, "payload_rows": len(payload_rows),
        "granularity_counts": {kind: sum(row["granularity"] == kind for row in payload_rows)
                               for kind in ("1d", "60m")},
        "accounts_mapped_to_online": mapped, "accounts_kept_for_station_only": isolated,
        "mapped_collisions_summed": mapping_collisions,
    }, ensure_ascii=False))
    if not payload_rows:
        return
    reply = post(args.url, token, "/api/usage/backfill", {
        "before": cutoff_ms, "dry_run": not args.apply, "usage_buckets": payload_rows,
    })
    if not reply.get("success"):
        raise RuntimeError("server rejected the backfill")
    result = reply["data"]
    print(json.dumps(result, ensure_ascii=False))
    if args.apply and result.get("committed"):
        for _ in range(100):
            flush = post(args.url, token, "/api/sync/flush", {})
            if not flush.get("success"):
                raise RuntimeError("the historical rows committed locally, but sync flush failed")
            status = post(args.url, token, "/api/sync/status", {})
            if int(status.get("data", {}).get("pending_rows", 0)) == 0:
                break
        else:
            raise RuntimeError("historical rows are still waiting in the sync outbox")
        after = post(args.url, token, "/api/usage/yearly", {}).get("data", {})
        days = after.get("days", [])
        print(json.dumps({
            "updated_first_day": days[0]["date"] if days else None,
            "updated_last_day": days[-1]["date"] if days else None,
            "recorded_days": len(days), "requests": after.get("requests"), "tokens": after.get("tokens"),
        }, ensure_ascii=False))


if __name__ == "__main__":
    main()
