import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { FiArrowUpRight } from "react-icons/fi";
import { usageApi } from "../../../api/instance";
import type { YearlyUsageReport } from "../../../../shared/modules/usage/usage.interface";
import NeuralLogo from "../../home/components/NeuralLogo";
import "./UsageYearBanner.css";

const compact = new Intl.NumberFormat("en-US", { notation: "compact", maximumFractionDigits: 1 }).format;
const full = new Intl.NumberFormat("en-US").format;

export default function UsageYearBanner() {
    const [report, setReport] = useState<YearlyUsageReport>();

    useEffect(() => {
        let ignore = false;
        usageApi.yearly({}).then(({ success, data }) => {
            if (!ignore && success && data) setReport(data);
        }).catch(() => {});
        return () => { ignore = true; };
    }, []);

    const year = report?.year ?? new Date().getFullYear();
    const label = report
        ? `Open your ${year} usage recap: ${full(report.requests)} requests and ${full(report.tokens)} tokens.`
        : `Open your ${year} usage recap.`;

    return (
        <Link to="/profile/yearly" className="profile-year-banner" aria-label={label}>
            <div className="profile-year-banner-copy">
                <div className="profile-year-banner-kicker">
                    <span className="profile-year-banner-mark" aria-hidden="true"><NeuralLogo /></span>
                    <span>EHEX Annual Wrapped</span>
                </div>
                <h2>Your year <span>in usage.</span></h2>
                <p>Requests, models and milestones from your API year, gathered into one visual recap.</p>
                <span className="profile-year-banner-action">Open your recap <FiArrowUpRight aria-hidden="true" /></span>
            </div>
            <div className="profile-year-pass" aria-hidden="true">
                <div className="profile-year-pass-head"><span>Annual edition</span><span>EHEX</span></div>
                <strong className="profile-year-pass-year">{year}</strong>
                {report ? (
                    <div className="profile-year-pass-stats">
                        <span><b>{compact(report.tokens)}</b><small>tokens</small></span>
                        <span><b>{compact(report.requests)}</b><small>requests</small></span>
                    </div>
                ) : (
                    <span className="profile-year-pass-note">Your year in numbers</span>
                )}
            </div>
        </Link>
    );
}
