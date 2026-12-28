import { useState } from "react";
import type { CSSProperties } from "react";
import type { YearlyUsageAmount, YearlyUsageDay, YearlyUsageReport, YearlyUsageTokens } from "../../../shared/modules/usage/usage.interface";

export const full = new Intl.NumberFormat("en-US").format;
export const compact = new Intl.NumberFormat("en-US", { notation: "compact", maximumFractionDigits: 2 }).format;
export const percent = new Intl.NumberFormat("en-US", { style: "percent", maximumFractionDigits: 1 }).format;
const monthFormat = new Intl.DateTimeFormat("en-US", { month: "short", timeZone: "UTC" });
export const month = (index: number) => monthFormat.format(new Date(Date.UTC(2000, index, 1)));

const yuan = new Intl.NumberFormat("en-US", { style: "currency", currency: "CNY", currencyDisplay: "narrowSymbol" }).format;
const deepSeekPricing = "https://api-docs.deepseek.com/zh-cn/quick_start/pricing/";
// Published DeepSeek Flash off-peak rates in CNY per million tokens.
const flashRates = { input: 1, cached: 0.02, output: 4 };

function tokenMix(usage: YearlyUsageTokens) {
    const input = Math.max(0, usage.inputTokens ?? 0);
    const cached = Math.max(0, Math.min(input, usage.cachedTokens ?? 0));
    const untracked = Math.max(0, Math.min(input - cached, usage.untrackedCacheInputTokens ?? 0));
    return { input: input - cached - untracked, cached, untracked, output: Math.max(0, usage.outputTokens ?? 0) };
}

export function UsageEstimate({ report }: { report: YearlyUsageReport }) {
    const mix = tokenMix(report);
    const estimate = ((mix.input + mix.untracked) * flashRates.input + mix.cached * flashRates.cached + mix.output * flashRates.output) / 1e6;
    return (
        <div className="usage-year-estimate">
            <p><b>{yuan(estimate)}</b> at <a href={deepSeekPricing} target="_blank" rel="noreferrer">DeepSeek Flash off-peak rates</a></p>
            <p className="usage-year-fine">
                Equivalent cost for all recorded usage. Per 1M tokens: ¥1 input, ¥0.02 cached input, ¥4 output.
                {mix.untracked > 0 && ` Input with missing cache records (${compact(mix.untracked)}) is priced as uncached.`}
            </p>
        </div>
    );
}

export function UsageRose({ months, onInspect }: { months: YearlyUsageAmount[]; onInspect: () => void }) {
    const max = Math.max(1, ...months.map((amount) => amount.tokens));
    const peak = months.findIndex((amount) => amount.tokens === max);
    const [selected, setSelected] = useState(peak < 0 ? 0 : peak);
    const amount = months[selected];

    return (
        <figure className="usage-year-rose-figure" data-year-interactive>
            <figcaption className="usage-year-sr">Monthly tokens. The area of each sector represents the month's token count.</figcaption>
            <div className="usage-year-rose">
                {[1 / 3, 2 / 3, 1].map((scale) => (
                    <span className="usage-year-rose-guide" key={scale} aria-hidden="true" style={{ width: `${76 * scale}%` }} />
                ))}
                {months.map(({ tokens }, index) => {
                    if (tokens <= 0) return null;
                    return <span key={index} aria-hidden="true" className="usage-year-petal" data-selected={selected === index}
                        style={{
                            width: `${76 * Math.sqrt(tokens / max)}%`,
                            "--angle": `${index * 30 - 14}deg`,
                            animationDelay: `${125 + index * 52}ms`,
                        } as CSSProperties} />;
                })}
                {months.map((value, index) => {
                    const angle = index * Math.PI / 6;
                    const describe = value.requests ? `${full(value.tokens)} tokens` : "no records";
                    return <button type="button" className="usage-year-rose-month" key={index}
                        title={`${month(index)} · ${describe}`} aria-label={`${month(index)} · ${describe}`} aria-pressed={selected === index}
                        style={{ left: `${50 + 43 * Math.sin(angle)}%`, top: `${50 - 43 * Math.cos(angle)}%` }}
                        onFocus={() => { onInspect(); setSelected(index); }}
                        onClick={() => { onInspect(); setSelected(index); }}>{month(index)}</button>;
                })}
                <span className="usage-year-rose-pin" aria-hidden="true" />
            </div>
            <div className="usage-year-rose-value" aria-live="polite">
                <b>{month(selected)}</b>
                {amount.requests ? `${full(amount.tokens)} tokens · ${full(amount.requests)} requests` : "No recorded usage"}
            </div>
        </figure>
    );
}

interface ModelShare {
    name: string;
    tokens: number;
    color: string;
    lightText?: boolean;
}

export function ModelTreemap({ report }: { report: YearlyUsageReport }) {
    const colors = ["#253e8e", "#5068be", "#8d9de2", "#acb9ed", "#c5cef0"];
    const models: ModelShare[] = report.topModels
        .map((model, index) => ({ name: model.alias || "Unnamed model", tokens: model.tokens, color: colors[index], lightText: index <= 1 }))
        .filter((model) => model.tokens > 0);
    const remaining = report.tokens - models.reduce((total, model) => total + model.tokens, 0);
    if (remaining > 0) models.push({ name: "Other models", tokens: remaining, color: "#e5ddcb" });
    if (!models.length) return <p className="usage-year-fine">No model token usage was recorded.</p>;

    // The rank-one model takes a full-height tile. The remaining tiles are stacked
    // in two columns, each weighted by the sum of its models' token counts.
    const rest = models.slice(1);
    const half = Math.floor(rest.length / 2);
    const columns = [[models[0]], rest.slice(0, half), rest.slice(half)].filter((column) => column.length);
    const tracks = (weights: number[]) => weights.map((weight) => `minmax(0, ${weight}fr)`).join(" ");
    const weight = (column: ModelShare[]) => column.reduce((total, model) => total + model.tokens, 0);
    return (
        <figure className="usage-year-model-figure">
            <div className="usage-year-treemap" aria-hidden="true" style={{ gridTemplateColumns: tracks(columns.map(weight)) }}>
                {columns.map((column, index) => (
                    <div className="usage-year-treemap-column" key={index} style={{ gridTemplateRows: tracks(column.map((model) => model.tokens)) }}>
                        {column.map((model) => <div key={model.name} className="usage-year-tile" data-light={model.lightText}
                            title={`${model.name} · ${full(model.tokens)} tokens`} style={{ backgroundColor: model.color }}>
                            <span>{model.name}</span><b>{percent(model.tokens / report.tokens)}</b>
                        </div>)}
                    </div>
                ))}
            </div>
            <figcaption className="usage-year-model-key">
                {models.map((model) => <span key={model.name} title={`${full(model.tokens)} tokens`}>
                    <i aria-hidden="true" style={{ backgroundColor: model.color }} />{model.name} <b>{percent(model.tokens / report.tokens)}</b>
                </span>)}
            </figcaption>
        </figure>
    );
}

const peakShare = 0.01;
const dailyAverageFormat = new Intl.NumberFormat("en-US", { maximumFractionDigits: 2 }).format;
const recordDate = new Intl.DateTimeFormat("en-US", { month: "long", day: "numeric", timeZone: "UTC" });
const recordMetrics = [
    { key: "tokens", label: "Most tokens in a day", format: compact },
    { key: "requests", label: "Most requests in a day", format: full },
] as const;

export function UsageDailyRecords({ days }: { days: YearlyUsageDay[] }) {
    return (
        <section className="usage-year-data usage-year-records">
            <h1>Daily records</h1>
            {recordMetrics.map(({ key, label, format }) => {
                const record = days.reduce<YearlyUsageDay | undefined>(
                    (peak, day) => !peak || day[key] > peak[key] ? day : peak, undefined,
                );
                if (!record) return null;
                const maximum = record[key];
                const included = days.filter((day) => day[key] >= maximum * peakShare);
                const mean = included.reduce((sum, day) => sum + day[key], 0) / included.length;
                const average = key === "requests" ? Math.floor(mean) : mean;
                return (
                    <section key={key} className="usage-year-record" aria-label={label}>
                        <div className="usage-year-record-peak">
                            <h2>{label}</h2>
                            <p title={full(maximum)}>{format(maximum)}</p>
                            {maximum > 0 && <time dateTime={record.date}>{recordDate.format(new Date(`${record.date}T00:00:00Z`))}</time>}
                        </div>
                        <div className="usage-year-record-bars">
                            <div className="usage-year-record-bar-label">Record</div>
                            <div className="usage-year-record-track" aria-hidden="true"><span style={{ width: maximum > 0 ? "100%" : "0%" }} /></div>
                            <div className="usage-year-record-bar-label">
                                <span>Daily average <small>· {included.length} {included.length === 1 ? "day" : "days"}</small></span>
                                <b title={dailyAverageFormat(average)}>{format(average)}</b>
                            </div>
                            <div className="usage-year-record-track" data-average aria-hidden="true">
                                <span style={{ width: maximum > 0 ? `${100 * average / maximum}%` : "0%" }} />
                            </div>
                        </div>
                    </section>
                );
            })}
            <p className="usage-year-record-note">Each average includes recorded days at or above {percent(peakShare)} of that metric’s peak.</p>
        </section>
    );
}
