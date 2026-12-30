import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import { FiArrowLeft, FiArrowRight, FiArrowUpRight, FiPause, FiPlay, FiRotateCcw } from "react-icons/fi";
import type { YearlyUsageReport } from "../../../shared/modules/usage/usage.interface";
import NeuralLogo from "../home/components/NeuralLogo";
import { usageYearCopy as copy } from "./usageYearCopy";
import { compact, full, month, percent, ModelTreemap, UsageDailyRecords, UsageEstimate, UsageRose } from "./UsageYearCharts";
import { UsageYearShare } from "./UsageYearShare";
import "./UsageYearStory.css";

const CHAPTER_MS = 9000;
const chapters = [copy.cover, copy.usage, copy.models, copy.activity, "Daily records", copy.summary];
const last = chapters.length - 1;

interface UsageYearStoryProps {
    report?: YearlyUsageReport;
    year?: number;
    currentYear?: number;
    failed?: boolean;
    back?: ReactNode;
    onYearChange?: (year: number) => void;
    onRetry?: () => void;
}

export function UsageYearStory({ report, year, currentYear, failed, back, onYearChange, onRetry }: UsageYearStoryProps) {
    const [step, setStep] = useState(0);
    const [playback, setPlayback] = useState<"manual" | "playing" | "paused">("manual");
    const clock = useRef({ step: 0, elapsed: 0 });
    const canNavigate = !!report?.requests;
    const deployed = report?.deployedAt;
    const deployedLabel = deployed?.replace("T", " ").replace(/([+-]\d{2}:\d{2})$/, " UTC$1").replace(/Z$/, " UTC");

    function goTo(index: number) {
        setPlayback("manual");
        setStep(index);
    }

    function pause() {
        setPlayback((mode) => mode === "playing" ? "paused" : mode);
    }

    function togglePlayback() {
        if (playback === "playing") {
            pause();
        } else {
            if (step === 0 || (step === last && playback === "manual")) setStep(1);
            setPlayback("playing");
        }
    }

    useEffect(() => {
        if (clock.current.step !== step || playback === "manual") clock.current = { step, elapsed: 0 };
        if (playback !== "playing" || !canNavigate) return;
        const chapter = clock.current;
        const startedAt = performance.now();
        const timer = window.setTimeout(() => {
            if (step < last) setStep(step + 1);
            else setPlayback("manual");
        }, Math.max(0, CHAPTER_MS - chapter.elapsed));
        return () => {
            window.clearTimeout(timer);
            chapter.elapsed += performance.now() - startedAt;
        };
    }, [step, playback, canNavigate]);

    useEffect(() => {
        if (!canNavigate) return;
        function navigate(event: KeyboardEvent) {
            if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
            if (event.target instanceof HTMLElement && event.target.closest("input, select, textarea, [contenteditable], [data-year-interactive]")) return;
            if (event.key === "ArrowRight" || event.key === "ArrowLeft") {
                event.preventDefault();
                const delta = event.key === "ArrowRight" ? 1 : -1;
                setPlayback("manual");
                setStep((value) => Math.min(last, Math.max(0, value + delta)));
            }
        }
        window.addEventListener("keydown", navigate);
        return () => window.removeEventListener("keydown", navigate);
    }, [canNavigate]);

    const playLabel = playback === "playing" ? copy.pause :
        playback === "paused" ? copy.resume : step === last ? copy.replay : copy.play;

    return (
        <div className="usage-year" lang="en" data-step={step} data-playback={playback}
            style={{ "--chapter-time": `${CHAPTER_MS}ms` } as CSSProperties}>
            <div className="usage-year-ambient" aria-hidden="true" />
            <header className="usage-year-header">
                <div className="usage-year-brand">
                    <span className="usage-year-brand-mark" aria-hidden="true"><NeuralLogo /></span>
                    <span>{copy.brand}</span>
                    {report && <span className="usage-year-scope">{report.scope === "station" ? copy.station : copy.account}</span>}
                </div>
                <div className="usage-year-actions">
                    {currentYear && onYearChange && (
                        <select aria-label={copy.year} value={year ?? currentYear} onChange={(event) => {
                            goTo(0);
                            onYearChange(Number(event.target.value));
                        }}>
                            {[currentYear, currentYear - 1, currentYear - 2].map((option) => <option key={option}>{option}</option>)}
                        </select>
                    )}
                    {back && <div className="usage-year-back"><FiArrowUpRight aria-hidden="true" />{back}</div>}
                </div>
            </header>

            <nav className="usage-year-progress" aria-label={copy.sections}>
                {chapters.map((chapter, index) => (
                    <button key={chapter} type="button" aria-label={chapter} title={chapter} aria-current={step === index ? "step" : undefined}
                        disabled={!report || (!canNavigate && index !== 0 && index !== last)}
                        data-past={step > index} onClick={() => goTo(index)}>
                        <span className="usage-year-progress-track" aria-hidden="true"><span /></span>
                    </button>
                ))}
            </nav>

            <main className="usage-year-stage" key={step} aria-label={chapters[step]}>
                {!report && (
                    <div className="usage-year-state" role="status">
                        <h1>{copy.title}</h1>
                        <p>{failed ? copy.error : copy.loading}</p>
                        {failed && <button type="button" className="usage-year-primary" onClick={onRetry}>{copy.retry}</button>}
                    </div>
                )}
                {report && !report.requests && step !== last && (
                    <div className="usage-year-state" role="status">
                        <h1>{report.year} · {copy.title}</h1>
                        <p>{copy.empty}</p>
                        <button type="button" className="usage-year-primary" onClick={() => goTo(last)}>{copy.viewSummary}</button>
                    </div>
                )}
                {report && canNavigate && step === 0 && (
                    <section className="usage-year-cover">
                        <div className="usage-year-cover-copy">
                            <h1><span className="sr-only">{report.year} </span>{copy.title}</h1>
                            <button type="button" className="usage-year-primary" onClick={togglePlayback}><FiPlay aria-hidden="true" />{copy.start}</button>
                        </div>
                        <div className="usage-year-digits" aria-hidden="true">
                            {Array.from(String(report.year), (digit, index) => (
                                <span className="usage-year-digit" key={index}>
                                    <span style={{ animationDelay: `${110 + index * 105}ms` }}>{digit}</span>
                                </span>
                            ))}
                        </div>
                    </section>
                )}
                {report && canNavigate && step === 1 && <UsageTotals report={report} onInspect={pause} />}
                {report && canNavigate && step === 2 && <UsageModels report={report} />}
                {report && canNavigate && step === 3 && <UsageActivity report={report} onInspect={pause} />}
                {report && canNavigate && step === 4 && <UsageDailyRecords days={report.days} />}
                {report && step === last && <UsageYearShare report={report} onInspect={pause} />}
            </main>

            <footer className="usage-year-footer">
                <div className="usage-year-deployment">
                    {deployed && <><span>{copy.deployed}</span><time dateTime={deployed}>{deployedLabel}</time></>}
                </div>
                {canNavigate && (
                    <div className="usage-year-controls">
                        {step > 0 && <button type="button" className="usage-year-playback" aria-label={playLabel} title={playLabel} onClick={togglePlayback}>
                            {playback === "playing" ? <FiPause aria-hidden="true" /> : <FiPlay aria-hidden="true" />}
                        </button>}
                        <button type="button" aria-label={copy.previous} title={copy.previous} disabled={step === 0} onClick={() => goTo(step - 1)}><FiArrowLeft aria-hidden="true" /></button>
                        <span aria-live="polite">{step + 1} / {chapters.length}</span>
                        <button type="button" aria-label={step === last ? copy.restart : copy.next}
                            title={step === last ? copy.restart : copy.next} onClick={() => goTo(step === last ? 0 : step + 1)}>
                            {step === last ? <FiRotateCcw aria-hidden="true" /> : <FiArrowRight aria-hidden="true" />}
                        </button>
                    </div>
                )}
            </footer>
        </div>
    );
}

function UsageTotals({ report, onInspect }: { report: YearlyUsageReport; onInspect: () => void }) {
    return (
        <section className="usage-year-data usage-year-split usage-year-totals">
            <div className="usage-year-lead">
                <h1>{copy.tokens}</h1>
                <AnimatedNumber value={report.tokens} format={compact} />
                <p className="usage-year-description">across <b>{full(report.requests)}</b> {copy.requests}</p>
                <dl className="usage-year-breakdown">
                    <div><dt>{copy.input}</dt><dd title={full(report.inputTokens)}>{compact(report.inputTokens)}</dd></div>
                    <div><dt>{copy.cached}</dt><dd title={full(report.cachedTokens)}>{compact(report.cachedTokens)}</dd></div>
                    <div><dt>{copy.output}</dt><dd title={full(report.outputTokens)}>{compact(report.outputTokens)}</dd></div>
                </dl>
                <UsageEstimate report={report} />
            </div>
            <UsageRose months={report.months} onInspect={onInspect} />
        </section>
    );
}

function UsageModels({ report }: { report: YearlyUsageReport }) {
    const topModel = report.topModels[0];
    const alias = topModel?.alias;
    const displayName = alias ? alias.replace(/[-_]+/g, " ").replace(/^deepseek\b/i, "DeepSeek") : copy.unknownModel;
    const topShare = report.tokens > 0 && topModel ? topModel.tokens / report.tokens : 0;
    return (
        <section className="usage-year-data usage-year-models">
            <header className="usage-year-model-heading">
                <div className="usage-year-lead">
                    <h1>{copy.topModel}</h1>
                    <p className="usage-year-model-hero" title={alias}>{displayName}</p>
                </div>
                <div>
                    <p className="usage-year-description"><b>{percent(topShare)}</b> of recorded tokens</p>
                    <p className="usage-year-fine">{full(report.modelCount)} {report.modelCount === 1 ? "model" : "models"} used</p>
                </div>
            </header>
            <ModelTreemap report={report} />
        </section>
    );
}

function UsageActivity({ report, onInspect }: { report: YearlyUsageReport; onInspect: () => void }) {
    const scrollRef = useRef<HTMLDivElement>(null);
    // The heatmap is wider than a phone screen. Open it on the most recent
    // weeks — the part a reader cares about first — instead of January. On a
    // wide viewport the grid fits and this is a no-op.
    useLayoutEffect(() => {
        const el = scrollRef.current;
        if (el) el.scrollLeft = el.scrollWidth;
    }, []);
    const daily = new Map(report.days.map((day) => [day.date, day.requests]));
    const peak = report.days.reduce<(typeof report.days)[number] | undefined>(
        (busiest, day) => !busiest || day.requests > busiest.requests ? day : busiest, undefined,
    );
    const start = Date.UTC(report.year, 0, 1);
    const dayMs = 86_400_000;
    const daysInYear = (Date.UTC(report.year + 1, 0, 1) - start) / dayMs;
    const offset = (new Date(start).getUTCDay() + 6) % 7;
    const weeks = Math.ceil((daysInYear + offset) / 7);
    const firstRecorded = report.days[0]?.date ?? "";
    const lastRecorded = report.days[report.days.length - 1]?.date ?? "";

    return (
        <section className="usage-year-data usage-year-activity">
            <div className="usage-year-lead">
                <h1>{copy.activeDays}</h1>
                <div className="usage-year-activity-lead">
                    <AnimatedNumber value={report.days.length} />
                    <p className="usage-year-description">Longest streak<br /><b>{full(report.longestStreak)} {report.longestStreak === 1 ? "day" : "days"}</b></p>
                </div>
            </div>
            <figure className="usage-year-chart">
                <figcaption>{copy.heatmap}</figcaption>
                <div ref={scrollRef} className="usage-year-calendar-scroll" tabIndex={0} data-year-interactive aria-label={copy.heatmap} onFocus={onInspect}>
                    <div className="usage-year-calendar" style={{ gridTemplateColumns: `repeat(${weeks}, minmax(7px, 1fr))` }}>
                        {report.months.map((_, index) => {
                            const day = (Date.UTC(report.year, index, 1) - start) / dayMs;
                            return <span className="usage-year-calendar-month" key={index} style={{ gridColumn: Math.floor((day + offset) / 7) + 1 }}>{month(index)}</span>;
                        })}
                        {Array.from({ length: daysInYear }, (_, index) => {
                            const date = new Date(start + index * dayMs).toISOString().slice(0, 10);
                            const requests = daily.get(date) ?? 0;
                            const level = requests ? Math.ceil(4 * Math.sqrt(requests / (peak?.requests || 1))) : 0;
                            return <span key={date} className="usage-year-cell" data-level={level}
                                data-outside={date < firstRecorded || date > lastRecorded}
                                title={`${date} · ${requests ? `${full(requests)} ${copy.requests}` : copy.noRecords}`}
                                style={{
                                    gridColumn: Math.floor((index + offset) / 7) + 1,
                                    gridRow: 2 + (index + offset) % 7,
                                    animationDelay: requests ? `${190 + Math.floor(index / 7) * 19}ms` : undefined,
                                }} />;
                        })}
                    </div>
                </div>
                <div className="usage-year-calendar-footer">
                    <div className="usage-year-legend" aria-hidden="true">
                        {copy.less}{[0, 1, 2, 3, 4].map((level) => <span className="usage-year-cell" data-level={level} key={level} />)}{copy.more}
                    </div>
                </div>
            </figure>
        </section>
    );
}

function AnimatedNumber({ value, format = full }: { value: number; format?: (value: number) => string }) {
    return (
        <strong className="usage-year-number" title={full(value)}>
            <span className="sr-only">{full(value)}</span>
            <span className="usage-year-reels" aria-hidden="true">
                {Array.from(format(value), (character, index) => {
                    if (!/^[0-9]$/.test(character)) return <span key={index}>{character}</span>;
                    const digit = Number(character);
                    return (
                        <span className="usage-year-reel" key={index}>
                            <span className="usage-year-reel-strip" style={{ animationDelay: `${115 + index * 65}ms` }}>
                                {Array.from({ length: 10 }, (_, row) => <span key={row}>{(digit + row + 1) % 10}</span>)}
                            </span>
                        </span>
                    );
                })}
            </span>
        </strong>
    );
}
