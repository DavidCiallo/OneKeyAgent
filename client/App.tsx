import "./App.css";

import { BrowserRouter as Router, Routes, Route, Navigate, Outlet, useLocation } from "react-router-dom";
import { JSX, useEffect } from "react";
import AuthPage from "./pages/auth/AuthPage";
import VerifyPage from "./pages/auth/VerifyPage";
import HomePage from "./pages/home/HomePage";
import { AuthStatus, clearAuthData, getAuthStatus, getDefaultRoute, setUserInfo, showHomePage } from "./methods/auth";
import ModelPage from "./pages/model/ModelPage";
import ProviderPage from "./pages/provider/ProviderPage";
import UsagePage from "./pages/usage/UsagePage";
import UsageYearPage from "./pages/usage/UsageYearPage";
import AccountPage from "./pages/account/AccountPage";
import ProfilePage from "./pages/profile/ProfilePage";
import TermsPage from "./pages/terms/TermsPage";
import NoContentPage from "./pages/nocontent/NoContentPage";
import TopupPage from "./pages/topup/TopupPage";
import SettingsPage from "./pages/settings/SettingsPage";
import AuditPage from "./pages/audit/AuditPage";
import GroupPage from "./pages/group/GroupPage";
import { authApi } from "./api/instance";
import { AuthProvider, useAuth } from "./methods/auth-context";

const PrivateRoute = ({ redirectPath = "/auth" }) => {
    const isAuthenticated = getAuthStatus() == AuthStatus.AUTH;
    const { setAuthInfo, resetAuth } = useAuth();

    useEffect(() => {
        if (!isAuthenticated) {
            clearAuthData();
            resetAuth();
            return;
        }
        authApi.alive({}).then(({ success, data }) => {
            if (!success) {
                clearAuthData();
                resetAuth();
            } else if (data) {
                setUserInfo({ email: localStorage.getItem("user_email") || "", is_admin: data.is_admin, roles: data.roles });
                setAuthInfo({ is_admin: data.is_admin, roles: data.roles });
            }
        });
    }, []);

    if (!isAuthenticated) return <Navigate to={redirectPath} replace />;
    return <Outlet />;
};

const ProtectedRoute = ({ name, children }: { name: string; children: JSX.Element }) => {
    const { hasPermission } = useAuth();
    return hasPermission(name, "menu") ? children : <Navigate to="/nocontent" replace />;
};

const TITLE_MAP: Record<string, string> = {
    "/home": "Home",
    "/auth": "Login",
    "/model": "Model",
    "/provider": "Provider",
    "/usage": "Usage",
    "/usage/yearly": "Year in Review",
    "/profile/yearly": "Year in Usage",
    "/account": "Account",
    "/profile": "Profile",
    "/subscription": "Subscription",
    "/settings": "Settings",
    "/audit": "Audit",
    "/nocontent": "No Content",
    "/terms": "Terms",
};

const TitleUpdater = () => {
    const location = useLocation();
    useEffect(() => {
        const pageName = TITLE_MAP[location.pathname];
        document.title = pageName ? `EHEX - ${pageName}` : "EHEX";
    }, [location.pathname]);
    return null;
};

// Where /home and unknown paths land when the home page is switched off: the
// login page, or the page the account would have reached by logging in.
const Fallback = () => {
    if (showHomePage()) return <Navigate to="/home" replace />;
    return <Navigate to={getAuthStatus() === AuthStatus.AUTH ? getDefaultRoute() : "/auth"} replace />;
};

const AppRoutes = () => {
    return (
        <Routes>
            <Route path="/home" element={showHomePage() ? <HomePage /> : <Fallback />} />
            <Route path="/auth" element={<AuthPage />} />
            <Route path="/verify" element={<VerifyPage />} />
            <Route path="/terms" element={<TermsPage />} />
            <Route element={<PrivateRoute />}>
                <Route path="/nocontent" element={<NoContentPage />} />
                <Route path="/model" element={<ProtectedRoute name="model"><ModelPage /></ProtectedRoute>} />
                <Route path="/provider" element={<ProtectedRoute name="provider"><ProviderPage /></ProtectedRoute>} />
                <Route path="/usage" element={<ProtectedRoute name="usage"><UsagePage /></ProtectedRoute>} />
                <Route path="/usage/yearly" element={<Navigate to="/profile/yearly" replace />} />
                <Route path="/profile/yearly" element={<ProtectedRoute name="profile"><UsageYearPage /></ProtectedRoute>} />
                <Route path="/account" element={<ProtectedRoute name="account"><AccountPage /></ProtectedRoute>} />
                <Route path="/group" element={<ProtectedRoute name="group"><GroupPage /></ProtectedRoute>} />
                <Route path="/profile" element={<ProtectedRoute name="profile"><ProfilePage /></ProtectedRoute>} />
                <Route path="/subscription" element={<ProtectedRoute name="subscription"><TopupPage /></ProtectedRoute>} />
                <Route path="/settings" element={<ProtectedRoute name="settings"><SettingsPage /></ProtectedRoute>} />
                <Route path="/audit" element={<ProtectedRoute name="audit"><AuditPage /></ProtectedRoute>} />
            </Route>
            <Route path="*" element={<Fallback />} />
        </Routes>
    );
};

const App = () => {
    return (
        <Router>
            <AuthProvider>
                <TitleUpdater />
                <AppRoutes />
            </AuthProvider>
        </Router>
    );
};

export default App;
