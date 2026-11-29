import { cleanup, render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { SoulDetail } from "./SoulDetail";

const mockUseSoul = vi.fn();

vi.mock("../api/hooks", () => ({
	useSoul: () => mockUseSoul(),
	useSoulJudgments: () => ({ data: [], loading: false, error: null, refetch: vi.fn() }),
	useSoulUptime: () => ({ data: null, loading: false, error: null, refetch: vi.fn() }),
}));
vi.mock("../components/HostMetricsPanel", () => ({
	HostMetricsPanel: ({ soulId }: { soulId: string }) => <div data-testid="host-metrics">{soulId}</div>,
}));
vi.mock("../components/LocationsPanel", () => ({
	LocationsPanel: () => <div data-testid="locations" />,
}));
vi.mock("../components/HeartbeatPanel", () => ({
	HeartbeatPanel: () => <div data-testid="heartbeat-panel" />,
}));

const base = { id: "soul-1", name: "web-01", enabled: true, tags: [], created_at: "2026-07-01T00:00:00Z", updated_at: "2026-07-01T00:00:00Z" };

function renderWith(soul: object) {
	mockUseSoul.mockReturnValue({
		soul, loading: false, error: null, refetch: vi.fn(), updateSoul: vi.fn(), deleteSoul: vi.fn(), forceCheck: vi.fn(),
	});
	render(
		<MemoryRouter initialEntries={["/souls/soul-1"]}>
			<Routes>
				<Route path="/souls/:id" element={<SoulDetail />} />
			</Routes>
		</MemoryRouter>,
	);
}

describe("SoulDetail host resources panel", () => {
	beforeEach(() => vi.clearAllMocks());
	afterEach(cleanup);

	it("shows the resource charts for a heartbeat soul with an agent block", () => {
		renderWith({ ...base, type: "heartbeat", target: "", agent: { cpu_percent: { warn: 80 } } });
		expect(screen.getByTestId("host-metrics")).toHaveTextContent("soul-1");
		expect(screen.getByTestId("heartbeat-panel")).toBeInTheDocument();
	});

	it("does not show them for a plain heartbeat soul or another type", () => {
		renderWith({ ...base, type: "heartbeat", target: "" });
		expect(screen.queryByTestId("host-metrics")).not.toBeInTheDocument();
		cleanup();
		renderWith({ ...base, type: "http", target: "https://example.com", agent: {} });
		expect(screen.queryByTestId("host-metrics")).not.toBeInTheDocument();
	});

	it("shows the locations panel for probed souls, not for heartbeat souls", () => {
		renderWith({ ...base, type: "http", target: "https://example.com" });
		expect(screen.getByTestId("locations")).toBeInTheDocument();
		cleanup();
		renderWith({ ...base, type: "heartbeat", target: "" });
		expect(screen.queryByTestId("locations")).not.toBeInTheDocument();
	});
});
