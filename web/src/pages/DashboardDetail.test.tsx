import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { DashboardDetail } from "./DashboardDetail";

const mockGet = vi.fn();
const mockPost = vi.fn();
const mockPut = vi.fn();
const mockNavigate = vi.fn();

vi.mock("react-router-dom", async () => {
	const actual = await vi.importActual("react-router-dom");
	return {
		...actual,
		useNavigate: () => mockNavigate,
	};
});

vi.mock("../api/client", () => ({
	api: {
		get: (...args: unknown[]) => mockGet(...(args as [string])),
		post: (...args: unknown[]) => mockPost(...(args as [string, unknown])),
		put: (...args: unknown[]) => mockPut(...(args as [string, unknown])),
	},
}));

vi.mock("../components/widgets/StatWidget", () => ({
	StatWidget: () => <div>Stat Widget</div>,
}));
vi.mock("../components/widgets/LineChartWidget", () => ({
	LineChartWidget: () => <div>Line Widget</div>,
}));
vi.mock("../components/widgets/BarChartWidget", () => ({
	BarChartWidget: () => <div>Bar Widget</div>,
}));
vi.mock("../components/widgets/GaugeWidget", () => ({
	GaugeWidget: () => <div>Gauge Widget</div>,
}));
vi.mock("../components/widgets/TableWidget", () => ({
	TableWidget: () => <div>Table Widget</div>,
}));

const dashboard = {
	id: "dash-1",
	name: "Operations",
	description: "Main operations dashboard",
	refresh_sec: 0,
	widgets: [
		{
			id: "widget-1",
			title: "Latency",
			type: "line_chart" as const,
			grid: { x: 0, y: 0, width: 4, height: 2 },
			query: { source: "judgments", metric: "latency", time_range: "24h" },
		},
	],
};

function renderAt(path: string) {
	render(
		<MemoryRouter initialEntries={[path]}>
			<Routes>
				<Route path="/dashboards/new" element={<DashboardDetail />} />
				<Route path="/dashboards/:id" element={<DashboardDetail />} />
			</Routes>
		</MemoryRouter>,
	);
}

describe("DashboardDetail", () => {
	beforeEach(() => {
		vi.clearAllMocks();
		mockGet.mockResolvedValue(dashboard);
		mockPost.mockResolvedValue({ id: "new-dashboard" });
		mockPut.mockResolvedValue(undefined);
	});

	afterEach(() => {
		vi.useRealTimers();
	});

	it("creates a new dashboard and navigates to it", async () => {
		renderAt("/dashboards/new");

		fireEvent.change(screen.getByLabelText("Name"), {
			target: { value: "Exec Overview" },
		});
		fireEvent.change(screen.getByLabelText("Description"), {
			target: { value: "KPIs" },
		});
		fireEvent.change(screen.getByLabelText("Refresh Interval"), {
			target: { value: "300" },
		});
		fireEvent.click(screen.getByRole("button", { name: /create dashboard/i }));

		await waitFor(() => {
			expect(mockPost).toHaveBeenCalledWith("/dashboards", {
				name: "Exec Overview",
				description: "KPIs",
				widgets: [],
				refresh_sec: 300,
			});
		});
		expect(mockNavigate).toHaveBeenCalledWith("/dashboards/new-dashboard");
	});

	it("shows not found state when dashboard fetch fails", async () => {
		mockGet.mockRejectedValueOnce(new Error("not found"));
		renderAt("/dashboards/dash-404");

		await waitFor(() => {
			expect(screen.getByText("Dashboard Not Found")).toBeInTheDocument();
		});
	});

	it("navigates from create controls and names an unnamed dashboard", async () => {
		renderAt("/dashboards/new");
		fireEvent.click(screen.getByLabelText("Back to dashboards"));
		fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
		expect(mockNavigate).toHaveBeenCalledTimes(2);
		expect(mockNavigate).toHaveBeenCalledWith("/dashboards");

		fireEvent.change(screen.getByLabelText("Name"), { target: { value: "   " } });
		fireEvent.click(screen.getByRole("button", { name: /create dashboard/i }));
		await waitFor(() => expect(mockPost).toHaveBeenCalledWith("/dashboards", expect.objectContaining({ name: "New Dashboard", widgets: [] })));
	});

	it("navigates out of the not-found state", async () => {
		mockGet.mockRejectedValueOnce(new Error("not found"));
		renderAt("/dashboards/missing");
		fireEvent.click(await screen.findByRole("button", { name: "Back to Dashboards" }));
		expect(mockNavigate).toHaveBeenCalledWith("/dashboards");
	});

	it("auto-refreshes at the configured interval and clears it on unmount", async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		mockGet.mockResolvedValue({ ...dashboard, refresh_sec: 1 });
		const { unmount } = render(
			<MemoryRouter initialEntries={["/dashboards/dash-1"]}>
				<Routes><Route path="/dashboards/:id" element={<DashboardDetail />} /></Routes>
			</MemoryRouter>,
		);
		await waitFor(() => expect(mockGet).toHaveBeenCalledOnce());
		await act(async () => {
			await vi.advanceTimersByTimeAsync(1000);
		});
		await waitFor(() => expect(mockGet).toHaveBeenCalledTimes(2));
		unmount();
	});

	it("refreshes, navigates back, and toggles editing controls", async () => {
		renderAt("/dashboards/dash-1");
		await screen.findByText("Operations");
		fireEvent.click(screen.getByLabelText("Back to dashboards"));
		expect(mockNavigate).toHaveBeenCalledWith("/dashboards");
		fireEvent.click(screen.getByLabelText("Refresh dashboard"));
		await waitFor(() => expect(mockGet).toHaveBeenCalledTimes(2));
		fireEvent.click(screen.getByRole("button", { name: "Edit" }));
		expect(screen.getByRole("button", { name: "Done Editing" })).toBeInTheDocument();
		fireEvent.click(screen.getByRole("button", { name: "Done Editing" }));
		expect(screen.getByRole("button", { name: "Edit" })).toBeInTheDocument();
	});

	it("renders every widget type and the unknown fallback", async () => {
		mockGet.mockResolvedValue({
			...dashboard,
			description: "",
			widgets: ["stat", "line_chart", "bar_chart", "gauge", "table", "unknown"].map((type, index) => ({
				id: `w-${index}`, title: type, type,
				grid: { x: 0, y: index, width: 2, height: 1 },
				query: { source: "souls", metric: "count", time_range: "24h" },
			})),
		});
		renderAt("/dashboards/dash-1");
		for (const text of ["Stat Widget", "Line Widget", "Bar Widget", "Gauge Widget", "Table Widget", "Unknown widget type"]) {
			expect(await screen.findByText(text)).toBeInTheDocument();
		}
	});

	it("says when the server failed, and tries again", async () => {
		mockGet.mockRejectedValueOnce(new Error("internal error"));
		renderAt("/dashboards/dash-1");
		expect(await screen.findByText("Could Not Load the Dashboard")).toBeInTheDocument();
		expect(screen.getByRole("alert")).toHaveTextContent("internal error");
		fireEvent.click(screen.getByRole("button", { name: "Try Again" }));
		expect(await screen.findByText("Operations")).toBeInTheDocument();
	});

	it("keeps the dashboard when a refresh fails", async () => {
		renderAt("/dashboards/dash-1");
		await screen.findByText("Operations");
		mockGet.mockRejectedValueOnce(new Error("offline"));
		fireEvent.click(screen.getByLabelText("Refresh dashboard"));
		expect(await screen.findByRole("alert")).toHaveTextContent("Could not refresh: offline");
		expect(screen.getByText("Line Widget")).toBeInTheDocument();
	});

	it("does not refresh over a form that is being filled in", async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		mockGet.mockResolvedValue({ ...dashboard, refresh_sec: 1 });
		renderAt("/dashboards/dash-1");
		await screen.findByText("Operations");
		fireEvent.click(screen.getByRole("button", { name: "Edit" }));
		fireEvent.click(screen.getByRole("button", { name: "Add Widget" }));
		fireEvent.change(screen.getByLabelText("Title"), { target: { value: "Half typed" } });
		const loads = mockGet.mock.calls.filter(([path]) => path === "/dashboards/dash-1").length;
		await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
		expect(mockGet.mock.calls.filter(([path]) => path === "/dashboards/dash-1")).toHaveLength(loads);
		expect(screen.getByLabelText("Title")).toHaveValue("Half typed");
	});

	const souls = { data: [{ id: "s1", name: "Shop" }] };
	const withMonitors = (stored: object) => mockGet.mockImplementation((path: string) => Promise.resolve(path.startsWith("/souls") ? souls : stored));
	const lastWidgets = () => (mockPut.mock.calls.at(-1)?.[1] as { widgets: Record<string, unknown>[] }).widgets;

	it("starts with a widget form, and cancels it", async () => {
		withMonitors({ ...dashboard, widgets: [] });
		renderAt("/dashboards/dash-1");
		fireEvent.click(await screen.findByRole("button", { name: "Add Your First Widget" }));
		expect(screen.getByRole("form", { name: "Add widget" })).toBeInTheDocument();
		fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
		expect(screen.queryByRole("form")).not.toBeInTheDocument();
		await act(async () => {});
	});

	it("adds the uptime of one monitor without a typed query", async () => {
		withMonitors(dashboard);
		mockPut.mockResolvedValue(undefined);
		renderAt("/dashboards/dash-1");
		await screen.findByText("Operations");
		fireEvent.click(screen.getByRole("button", { name: "Edit" }));
		fireEvent.click(screen.getByRole("button", { name: "Add Widget" }));
		const form = screen.getByRole("form", { name: "Add widget" });
		await screen.findByRole("option", { name: "Shop" });
		fireEvent.change(screen.getByLabelText("Monitor"), { target: { value: "s1" } });
		fireEvent.change(screen.getByLabelText("Period"), { target: { value: "7d" } });
		fireEvent.change(screen.getByLabelText("As"), { target: { value: "stat" } });
		fireEvent.change(screen.getByLabelText("Size"), { target: { value: "large" } });
		fireEvent.submit(form);
		await waitFor(() => expect(screen.queryByRole("form")).not.toBeInTheDocument());
		expect(lastWidgets()).toHaveLength(2);
		expect(lastWidgets()[1]).toMatchObject({
			title: "Uptime: Shop", type: "stat", grid: { width: 12, height: 4 },
			query: { source: "stats", metric: "uptime", time_range: "7d", filters: { soul_id: "s1" } },
		});
		expect(screen.getByText("Uptime: Shop")).toBeInTheDocument();
	});

	it("offers only displays that suit the measure", async () => {
		withMonitors(dashboard);
		renderAt("/dashboards/dash-1");
		await screen.findByText("Operations");
		fireEvent.click(screen.getByRole("button", { name: "Edit" }));
		fireEvent.click(screen.getByRole("button", { name: "Add Widget" }));
		fireEvent.change(screen.getByLabelText("Show"), { target: { value: "list" } });
		expect(screen.getByLabelText("As")).toHaveValue("table");
		expect(screen.getByLabelText("As")).toBeDisabled();
		expect(screen.queryByLabelText("Monitor")).not.toBeInTheDocument();
		expect(screen.queryByLabelText("Period")).not.toBeInTheDocument();
		await act(async () => {});
	});

	it("edits, moves and deletes widgets, and shows a failed save", async () => {
		const second = { ...dashboard.widgets[0], id: "widget-2", title: "Old", type: "stat", grid: { x: 0, y: 0, width: 5, height: 1 }, query: { source: "stats", metric: "odd", time_range: "2w", filters: { soul_id: "gone" } } };
		withMonitors({ ...dashboard, widgets: [dashboard.widgets[0], second] });
		mockPut.mockResolvedValue(undefined);
		renderAt("/dashboards/dash-1");
		await screen.findByText("Operations");
		fireEvent.click(screen.getByRole("button", { name: "Edit" }));

		fireEvent.click(screen.getByRole("button", { name: "Edit Old" }));
		expect(screen.getByText(/was not made with this form/)).toBeInTheDocument();
		expect(await screen.findByRole("option", { name: "Deleted monitor" })).toBeInTheDocument();
		expect(screen.getByLabelText("Size")).toHaveValue("keep");
		mockPut.mockRejectedValueOnce(new Error("disk full"));
		fireEvent.click(screen.getByRole("button", { name: "Save Widget" }));
		expect(await screen.findByRole("alert")).toHaveTextContent("disk full");
		fireEvent.click(screen.getByRole("button", { name: "Save Widget" }));
		await waitFor(() => expect(screen.queryByRole("form")).not.toBeInTheDocument());
		expect(lastWidgets()[1]).toMatchObject({ id: "widget-2", title: "Old", grid: { width: 5, height: 1 }, query: { time_range: "2w" } });

		await act(async () => { fireEvent.click(screen.getByRole("button", { name: "Move Old earlier" })); });
		expect(lastWidgets().map((w) => w.id)).toEqual(["widget-2", "widget-1"]);
		mockPut.mockRejectedValueOnce(new Error("no leader"));
		await act(async () => { fireEvent.click(screen.getByRole("button", { name: "Delete Latency" })); });
		expect(screen.getByRole("alert")).toHaveTextContent("Could not save: no leader");
		expect(screen.getByRole("region", { name: "Latency" })).toBeInTheDocument();
		await act(async () => { fireEvent.click(screen.getByRole("button", { name: "Delete Latency" })); });
		expect(lastWidgets().map((w) => w.id)).toEqual(["widget-2"]);
	});

	it("changes the dashboard's settings", async () => {
		mockGet.mockResolvedValue({ ...dashboard, refresh_sec: 15 });
		renderAt("/dashboards/dash-1");
		await screen.findByText("Operations");
		fireEvent.click(screen.getByRole("button", { name: "Edit" }));
		fireEvent.click(screen.getByRole("button", { name: "Settings" }));
		expect(screen.getByRole("option", { name: "15 seconds" })).toBeInTheDocument();
		fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Night shift" } });
		fireEvent.change(screen.getByLabelText("Description"), { target: { value: "" } });
		mockPut.mockRejectedValueOnce(new Error("no leader")).mockResolvedValueOnce(undefined);
		fireEvent.click(screen.getByRole("button", { name: "Save Settings" }));
		expect(await screen.findByRole("alert")).toHaveTextContent("no leader");
		fireEvent.click(screen.getByRole("button", { name: "Save Settings" }));
		expect(await screen.findByRole("heading", { name: "Night shift" })).toBeInTheDocument();
		expect(mockPut.mock.calls.at(-1)?.[1]).toMatchObject({ name: "Night shift", description: "", widgets: dashboard.widgets });
	});

	it("starts from a template, and says when creating failed", async () => {
		const template = { id: "t", name: "Overview", description: "Key numbers", refresh_sec: 30, widgets: dashboard.widgets };
		mockGet.mockResolvedValue([template]);
		renderAt("/dashboards/new");
		fireEvent.change(await screen.findByLabelText("Start with"), { target: { value: "t" } });
		mockPost.mockRejectedValueOnce(new Error("quota reached"));
		fireEvent.click(screen.getByRole("button", { name: "Create Dashboard" }));
		expect(await screen.findByRole("alert")).toHaveTextContent("quota reached");
		expect(mockPost).toHaveBeenLastCalledWith("/dashboards", expect.objectContaining({ name: "Overview", widgets: dashboard.widgets }));
	});
});
