import { SetupGuide } from "./pages/SetupGuide";
import { QueryClientProvider } from "@tanstack/react-query";
import { ReactQueryDevtools } from "@tanstack/react-query-devtools";
import { BrowserRouter, Navigate, Route, Routes } from "react-router-dom";
import { ProtectedRoute } from "./components/auth/ProtectedRoute";
import { Layout } from "./components/layout/Layout";
import { ErrorBoundary } from "./components/ui/ErrorBoundary";
import { PWAUpdatePrompt } from "./components/ui/PWAUpdatePrompt";
import { ToastContainer } from "./components/ui/ToastContainer";
import { AuthProvider } from "./contexts/AuthContext";
import { ModalProvider } from "./contexts/ModalContext";
import { ToastProvider } from "./contexts/ToastContext";
import { queryClient } from "./lib/queryClient";
import { ConfigurationPage } from "./pages/ConfigurationPage";
import { Dashboard } from "./pages/Dashboard";
import { LogsPage } from "./pages/LogsPage";
import { QueuePage } from "./pages/QueuePage";
import { TVGuidePage } from "./pages/TVGuidePage";
import { LibraryCleanupPage } from "./pages/LibraryCleanupPage";
import { ProcessorOverview, ProcessorPage } from "./pages/ProcessorPage";
import { useWorkspace } from "./hooks/useWorkspace";

function WorkspaceRoutes() {
	const workspace = useWorkspace();
	if (workspace.isError) {
		return (
			<div className="grid min-h-screen place-content-center gap-3 p-6 text-center">
				<p>Unable to connect to Tater Tube.</p>
				<button type="button" className="btn btn-primary" onClick={() => void workspace.refetch()}>
					Try again
				</button>
			</div>
		);
	}
	if (!workspace.data) {
		return (
			<output className="grid min-h-screen place-content-center">Connecting to Tater Tube…</output>
		);
	}
	const processor = workspace.data.role === "processor";
	return (
		<Routes>
			<Route
				path="/"
				element={
					<ProtectedRoute requireAdmin={processor}>
						<Layout workspace={workspace.data} />
					</ProtectedRoute>
				}
			>
				<Route
					path="setup"
					element={
						<ProtectedRoute requireAdmin>
							<SetupGuide processor={processor} />
						</ProtectedRoute>
					}
				/>
				<Route index element={processor ? <ProcessorOverview /> : <Dashboard />} />
				<Route
					path="library-cleanup"
					element={
						<ProtectedRoute requireAdmin>
							<LibraryCleanupPage />
						</ProtectedRoute>
					}
				/>
				{processor ? (
					<>
						<Route path="jobs" element={<ProcessorPage page="jobs" />} />
						<Route path="libraries" element={<ProcessorPage page="libraries" />} />
						<Route path="settings" element={<ProcessorPage page="settings" />} />
					</>
				) : (
					<>
						<Route path="tv-guide" element={<TVGuidePage />} />
						<Route path="queue" element={<QueuePage />} />
						<Route path="logs" element={<LogsPage />} />
						<Route
							path="config/:section?"
							element={
								<ProtectedRoute requireAdmin>
									<ConfigurationPage />
								</ProtectedRoute>
							}
						/>
					</>
				)}
				<Route path="*" element={<Navigate to="/" replace />} />
			</Route>
		</Routes>
	);
}

function App() {
	return (
		<QueryClientProvider client={queryClient}>
			<ToastProvider>
				<ModalProvider>
					<AuthProvider>
						<BrowserRouter>
							<ErrorBoundary>
								<div className="min-h-screen bg-base-100">
									<WorkspaceRoutes />
								</div>
							</ErrorBoundary>
							<ToastContainer />
							<PWAUpdatePrompt />
						</BrowserRouter>
					</AuthProvider>
				</ModalProvider>
			</ToastProvider>
			<ReactQueryDevtools initialIsOpen={false} />
		</QueryClientProvider>
	);
}

export default App;
