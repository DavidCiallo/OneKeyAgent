import { useEffect, useRef, useState } from "react";
import { FiDownload } from "react-icons/fi";
import type { YearlyUsageReport } from "../../../shared/modules/usage/usage.interface";
import NeuralLogo from "../home/components/NeuralLogo";
import { compact, full, percent } from "./UsageYearCharts";
import { usageYearCopy as copy } from "./usageYearCopy";

const width = 1120;
const height = 716;
const ink = "#1d2852";
const blue = "#233e97";
const paper = "#faf6ea";
const fonts = 'Inter, "Segoe UI", system-ui, sans-serif';

function drawSummary(ctx: CanvasRenderingContext2D, report: YearlyUsageReport, topModel: string, topShare?: number) {
    ctx.fillStyle = paper;
    ctx.fillRect(0, 0, width, height);

    function text(value: string, x: number, y: number, size: number, weight: number, color = ink, maxWidth?: number) {
        ctx.fillStyle = color;
        ctx.font = `${weight} ${size}px ${fonts}`;
        if (maxWidth === undefined) ctx.fillText(value, x, y);
        else ctx.fillText(value, x, y, maxWidth);
    }

    text(copy.brand, 124, 80, 31, 760);
    ctx.textAlign = "right";
    text(String(report.year), 1056, 80, 30, 690, blue);
    ctx.textAlign = "left";
    ctx.fillStyle = "#dbd8cb";
    ctx.fillRect(64, 107, 992, 2);

    text(copy.title, 64, 189, 70, 800, blue);
    text(report.scope === "station" ? copy.station : copy.account, 67, 224, 25, 500);

    ctx.fillStyle = blue;
    ctx.fillRect(64, 257, 574, 307);
    text(copy.tokens, 99, 314, 28, 610, "#e1e8fc");
    text(compact(report.tokens), 93, 450, 116, 800, "#fffaf0", 510);
    text(`${full(report.requests)} ${copy.requests}`, 100, 521, 31, 620, "#fffaf0", 503);

    ctx.fillStyle = "#dce5fc";
    ctx.fillRect(656, 257, 400, 145);
    text(copy.activeDays, 688, 308, 25, 610);
    text(full(report.days.length), 686, 374, 61, 780, blue);

    ctx.fillStyle = "#efdc87";
    ctx.fillRect(656, 419, 400, 145);
    text("Longest streak", 688, 470, 25, 610);
    text(`${full(report.longestStreak)} ${report.longestStreak === 1 ? "day" : "days"}`, 686, 536, 56, 780, blue);

    if (topModel) {
        text(copy.topModel, 65, 616, 23, 620, blue);
        text(topModel, 63, 665, 41, 760, ink, 750);
        if (topShare !== undefined) {
            ctx.textAlign = "right";
            text(`${percent(topShare)} of tokens`, 1056, 660, 25, 620, blue);
            ctx.textAlign = "left";
        }
    }
}

export function UsageYearShare({ report, onInspect }: { report: YearlyUsageReport; onInspect: () => void }) {
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const logoRef = useRef<HTMLSpanElement>(null);
    const [downloadUrl, setDownloadUrl] = useState("");
    const top = report.topModels[0];
    const topModel = top?.alias || (top ? copy.unknownModel : "");
    const topShare = top && report.tokens > 0 ? top.tokens / report.tokens : undefined;

    useEffect(() => {
        const canvas = canvasRef.current;
        const ctx = canvas?.getContext("2d");
        if (!canvas || !ctx) return;
        drawSummary(ctx, report, topModel, topShare);

        let disposed = false;
        let objectUrl = "";
        function prepareDownload() {
            canvas?.toBlob((blob) => {
                if (!blob || disposed) return;
                objectUrl = URL.createObjectURL(blob);
                setDownloadUrl(objectUrl);
            }, "image/png");
        }

        const svg = logoRef.current?.querySelector("svg")?.cloneNode(true) as SVGSVGElement | undefined;
        const logo = new Image();
        if (svg) {
            svg.setAttribute("width", "52");
            svg.setAttribute("height", "52");
            svg.setAttribute("color", blue);
            logo.onload = () => {
                ctx.drawImage(logo, 66, 42, 52, 52);
                prepareDownload();
            };
            logo.onerror = prepareDownload;
            logo.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(new XMLSerializer().serializeToString(svg))}`;
        } else {
            prepareDownload();
        }
        return () => {
            disposed = true;
            if (objectUrl) URL.revokeObjectURL(objectUrl);
            logo.onload = null;
            logo.onerror = null;
        };
    }, [report, topModel, topShare]);

    const summary = [
        `${copy.brand} ${report.year} ${copy.title}`,
        `${full(report.tokens)} tokens across ${full(report.requests)} requests`,
        `${full(report.days.length)} active days`,
        `Longest streak: ${full(report.longestStreak)} days`,
        ...(topModel ? [`Top model: ${topModel}`] : []),
    ].join(". ");

    return (
        <section className="usage-year-share">
            <h1 className="sr-only">{copy.summary}</h1>
            <span className="sr-only" ref={logoRef} aria-hidden="true"><NeuralLogo /></span>
            <canvas ref={canvasRef} width={width} height={height} role="img" aria-label={summary}>{summary}</canvas>
            {downloadUrl ? (
                <a className="usage-year-primary" href={downloadUrl} download={`EHEX-${report.year}-Year-in-Usage.png`} onClick={onInspect}>
                    <FiDownload aria-hidden="true" />{copy.saveImage}
                </a>
            ) : <button type="button" className="usage-year-primary" disabled>{copy.saveImage}</button>}
        </section>
    );
}
