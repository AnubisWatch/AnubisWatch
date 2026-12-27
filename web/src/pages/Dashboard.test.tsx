import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Dashboard } from "./Dashboard";

const dashboardMocks = vi.hoisted(() => ({
	useSouls: vi.fn(),
	useStats: vi.fn(),
	useClusterStatus: vi.fn(),
	useClusterPeers: vi.fn(),
	useActivity: vi.fn(),
	useRules: vi.fn(),
	useChannels: vi.fn(),
}));

const printMock = vi.fn();

vi.mock("../api/hooks", async () => {
	const actual = await vi.importActual("../api/hooks");
	return {
		...actual,
		useSouls: dashboardMocks.useSouls,
		useStats: dashboardMocks.useStats,
		useClusterStatus: dashboardMocks.useClusterStatus,
		useClusterPeers: dashboardMocks.useClusterPeers,
		useActivity: dashboardMocks.useActivity,
		useRules: dashboardMocks.useRules,
		useChannels: dashboardMocks.useChannels,
	};
});

vi.mock("../components/EventsFeed", () => ({
	EventsFeed: () => <div>Live feed</div>,
}));

describe("Dashboard", () => {
	beforeEach(() => {
		vi.clearAllMocks();
		Object.defineProperty(window, "print", {
			value: printMock,
			configurable: true,
		});
		dashboardMocks.useSouls.mockReturnValue({
			souls: [
				{
					id: "soul-1",
					name: "Payments API",
					target: "https://payments.example.com",
					enabled: true,
					status: "healthy",
				},
				{
					id: "soul-2",
					name: "Billing Worker",
					target: "https://billing.example.com",
					enabled: false,
					status: "unhealthy",
				},
			],
			refetch: vi.fn().mockResolvedValue(undefined),
		});
		dashboardMocks.useStats.mockReturnValue({
			data: {
				souls: { total: 2, healthy: 1, degraded: 0, dead: 1 },
				judgments: { today: 12, failures: 1, avg_latency_ms: 140 },
				alerts: { channels: 2, rules: 1, active_incidents: 1 },
			},
			refetch: vi.fn().mockResolvedValue(undefined),
		});
		dashboardMocks.useClusterStatus.mockReturnValue({
			data: { is_clustered: true, peer_count: 3 },
		});
		dashboardMocks.useClusterPeers.mockReturnValue({ data: null, refetch: vi.fn().mockResolvedValue(undefined) });
		dashboardMocks.useActivity.mockReturnValue({
			data: { range: "24h", step_seconds: 3600, points: [
				{ start: "2026-07-06T09:00:00Z", checks: 0, up: 0, failures: 0, uptime_percent: null, avg_latency_ms: 0 },
				{ start: "2026-07-06T10:00:00Z", checks: 2, up: 1, failures: 1, uptime_percent: 50, avg_latency_ms: 250 },
			] },
			refetch: vi.fn().mockResolvedValue(undefined),
		});
		dashboardMocks.useRules.mockReturnValue({ rules: [{ id: "r1" }], loading: false });
		dashboardMocks.useChannels.mockReturnValue({ channels: [{ id: "c1" }], loading: false });
	});

	afterEach(() => {
		vi.useRealTimers();
	});

	it("does not claim that nothing is down before the monitors are loaded", () => {
		dashboardMocks.useSouls.mockReturnValue({ souls: [], loading: true, error: null, refetch: vi.fn() });
		const { rerender } = render(<MemoryRouter><Dashboard /></MemoryRouter>);
		expect(screen.queryByText("Nothing is down")).not.toBeInTheDocument();
		expect(screen.queryByText("No monitors yet")).not.toBeInTheDocument();
		expect(screen.getAllByText("Loading…").length).toBeGreaterThan(0);
		dashboardMocks.useSouls.mockReturnValue({ souls: [], loading: false, error: "boom", refetch: vi.fn() });
		rerender(<MemoryRouter><Dashboard /></MemoryRouter>);
		expect(screen.queryByText("Nothing is down")).not.toBeInTheDocument();
		expect(screen.getAllByText("Could not be loaded").length).toBeGreaterThan(0);
	});

	it("renders stats, charts, system status, recent souls, and quick actions", () => {
		render(
			<MemoryRouter>
				<Dashboard />
			</MemoryRouter>,
		);

		expect(
			screen.getByRole("heading", { name: "Overview" }),
		).toBeInTheDocument();
		expect(screen.getAllByText("Monitors")).toHaveLength(2);
		expect(screen.getByText("Down")).toBeInTheDocument();
		expect(screen.getByText("Average response").parentElement?.parentElement).toHaveTextContent("140 ms");
		expect(screen.queryByText("+2")).not.toBeInTheDocument();
		expect(screen.queryByText("Get started")).not.toBeInTheDocument();
		expect(screen.getByText("Activity Overview")).toBeInTheDocument();
		expect(screen.getByText("System Status")).toBeInTheDocument();
		expect(screen.getAllByText("Monitors")).toHaveLength(2);
		expect(screen.getByText("Live feed")).toBeInTheDocument();
		expect(screen.getByRole("link", { name: /Payments API/i })).toHaveAttribute(
			"href",
			"/souls/soul-1",
		);
		expect(
			screen.getByRole("link", { name: /Billing Worker/i }),
		).toHaveAttribute("href", "/souls/soul-2");
		expect(screen.getByRole("link", { name: /Add Monitor/i })).toHaveAttribute(
			"href",
			"/souls?new=1",
		);
	});

	it("refreshes and exports from the header actions", async () => {
		const refetchSouls = vi.fn().mockResolvedValue(undefined);
		const refetchStats = vi.fn().mockResolvedValue(undefined);
		dashboardMocks.useSouls.mockReturnValue({
			souls: [],
			refetch: refetchSouls,
		});
		dashboardMocks.useStats.mockReturnValue({
			data: {
				souls: { total: 0, healthy: 0, degraded: 0, dead: 0 },
				judgments: { today: 0, failures: 0, avg_latency_ms: 0 },
				alerts: { channels: 0, rules: 0, active_incidents: 0 },
			},
			refetch: refetchStats,
		});
		dashboardMocks.useClusterStatus.mockReturnValue({
			data: { is_clustered: false, peer_count: 0 },
		});
		dashboardMocks.useActivity.mockReturnValue({ data: null, refetch: vi.fn() });

		render(
			<MemoryRouter>
				<Dashboard />
			</MemoryRouter>,
		);

		fireEvent.click(screen.getByLabelText("Export dashboard as PDF"));
		expect(printMock).toHaveBeenCalled();

		fireEvent.click(screen.getByLabelText("Refresh dashboard"));
		await waitFor(() => {
			expect(refetchSouls).toHaveBeenCalled();
			expect(refetchStats).toHaveBeenCalled();
		});
	});

	it("handles invalid soul data, absent stats, and completes the refresh timer", async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		const refetchSouls = vi.fn().mockResolvedValue(undefined);
		const refetchStats = vi.fn().mockResolvedValue(undefined);
		dashboardMocks.useSouls.mockReturnValue({ souls: { slice: () => [] }, refetch: refetchSouls });
		dashboardMocks.useStats.mockReturnValue({ data: undefined, refetch: refetchStats });
		dashboardMocks.useClusterStatus.mockReturnValue({ data: undefined });
		dashboardMocks.useActivity.mockReturnValue({ data: null, refetch: vi.fn() });
		render(<MemoryRouter><Dashboard /></MemoryRouter>);
		expect(screen.getByText("Get started")).toBeInTheDocument();
		fireEvent.click(screen.getByLabelText("Refresh dashboard"));
		await waitFor(() => expect(refetchSouls).toHaveBeenCalledOnce());
		await act(async () => {
			await vi.advanceTimersByTimeAsync(500);
		});
		await waitFor(() => expect(screen.getByLabelText("Refresh dashboard")).not.toHaveClass("animate-spin"));
	});

	it("shows a monitor's real state and lists problems first", () => {
		dashboardMocks.useSouls.mockReturnValue({ souls: [
			{ id: "up", name: "Up one", target: "a", enabled: true, status: "healthy" },
			{ id: "off", name: "Paused one", target: "b", enabled: false, status: "unhealthy" },
			{ id: "down", name: "Down one", target: "c", enabled: true, status: "unhealthy" },
		], refetch: vi.fn() });
		render(<MemoryRouter><Dashboard /></MemoryRouter>);
		const rows = screen.getAllByRole("link", { name: / one/ });
		expect(rows.map((row) => row.textContent)).toEqual(["Down onecDown", "Up oneaHealthy", "Paused onebPaused"]);
		expect(rows[0].querySelector(".bg-rose-500")).toBeInTheDocument();
		// A monitor being down is not a fault of the probe engine.
		expect(screen.getByText("Probe Engine").parentElement).toHaveTextContent("Operational");
	});

	it("shows the empty state when no souls exist", () => {
		dashboardMocks.useSouls.mockReturnValue({ souls: [], refetch: vi.fn() });
		dashboardMocks.useStats.mockReturnValue({
			data: {
				souls: { total: 0, healthy: 0, degraded: 0, dead: 0 },
				judgments: { today: 0, failures: 0, avg_latency_ms: 0 },
				alerts: { channels: 0, rules: 0, active_incidents: 0 },
			},
			refetch: vi.fn(),
		});
		dashboardMocks.useClusterStatus.mockReturnValue({
			data: { is_clustered: false, peer_count: 0 },
		});
		dashboardMocks.useActivity.mockReturnValue({ data: null, refetch: vi.fn() });

		render(
			<MemoryRouter>
				<Dashboard />
			</MemoryRouter>,
		);

		expect(screen.getByText("The charts fill in as checks run.")).toBeInTheDocument();
		// The guide opens the forms; steps already done are not links.
		expect(screen.getByRole("link", { name: /1\. Add a monitor/ })).toHaveAttribute("href", "/souls?new=1");
		expect(screen.queryByRole("link", { name: /2\. Add a channel/ })).not.toBeInTheDocument();
		expect(screen.getByText("No monitors yet")).toBeInTheDocument();
	});
});
