import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { usageApi } from "../../api/instance";
import type { YearlyUsageReport } from "../../../shared/modules/usage/usage.interface";
import { UsageYearStory } from "./UsageYearStory";
import { usageYearCopy } from "./usageYearCopy";

export default function UsageYearPage() {
    const [year, setYear] = useState<number>();
    const [report, setReport] = useState<YearlyUsageReport>();
    const [currentYear, setCurrentYear] = useState<number>();
    const [failed, setFailed] = useState(false);
    const [attempt, setAttempt] = useState(0);

    useEffect(() => {
        let ignore = false;
        usageApi.yearly({ year }).then(({ success, data }) => {
            if (ignore) return;
            if (success && data) {
                setReport(data);
                setCurrentYear(data.currentYear);
            } else {
                setFailed(true);
            }
        }).catch(() => {
            if (!ignore) setFailed(true);
        });
        return () => { ignore = true; };
    }, [year, attempt]);

    return (
        <UsageYearStory
            report={report}
            year={year ?? report?.year}
            currentYear={currentYear}
            failed={failed}
            back={<Link to="/profile">{usageYearCopy.back}</Link>}
            onYearChange={(next) => {
                setReport(undefined);
                setFailed(false);
                setYear(next);
            }}
            onRetry={() => {
                setFailed(false);
                setAttempt(attempt + 1);
            }}
        />
    );
}
