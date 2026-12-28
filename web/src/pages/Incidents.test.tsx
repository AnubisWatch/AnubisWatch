import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { MemoryRouter } from 'react-router-dom'
import { Incidents } from "./Incidents";

const mockGet = vi.fn();
const mockPost = vi.fn();

vi.mock("../api/client", () => ({
	api: {
		get: (...args: unknown[]) => mockGet(...(args as [string])),
		post: (...args: unknown[]) => mockPost(...(args as [string])),
	},
}));

const incidents = [
	{
		id: "inc-1",
		rule_id: "rule-1",
		soul_id: "soul-1",
		soul_name: "Payments API",
		workspace_id: "default",
		status: "open" as const,
		severity: "critical" as const,
		started_at: "2026-07-06T08:00:00Z",
		escalation_level: 2,
	},
	{
		id: "inc-2",
		rule_id: "rule-2",
		soul_id: "soul-2",
		soul_name: "Billing Worker",
		workspace_id: "default",
		status: "acknowledged" as const,
		severity: "warning" as const,
		started_at: "2026-07-06T07:30:00Z",
		acked_at: "2026-07-06T07:45:00Z",
		acked_by: "anubis-admin",
		escalation_level: 0,
	},
	{
		id: "inc-3",
		rule_id: "rule-3",
		soul_id: "soul-3",
		workspace_id: "default",
		status: "resolved" as const,
		severity: "info" as const,
		started_at: "2026-07-05T07:30:00Z",
		resolved_at: "2026-07-05T08:00:00Z",
		resolved_by: "operator",
		escalation_level: 0,
	},
];

describe("Incidents", () => {
	beforeEach(() => {
		vi.clearAllMocks();
		mockGet.mockResolvedValue(incidents);
		mockPost.mockResolvedValue(undefined);
	});

	it("renders incidents, filters them, and shows action buttons by status", async () => {
		render(<Incidents />, { wrapper: MemoryRouter });

		await waitFor(() => {
			expect(screen.getByText("Payments API")).toBeInTheDocument();
			expect(screen.getByText("Billing Worker")).toBeInTheDocument();
			expect(screen.getByText("soul-3")).toBeInTheDocument();
		});

		expect(
			screen.getByText("Open", { selector: "p.text-gray-400.text-sm" })
				.nextElementSibling,
		).toHaveTextContent("1");
		expect(
			screen.getByText("Acknowledged", {
				selector: "p.text-gray-400.text-sm",
			}).nextElementSibling,
		).toHaveTextContent("1");
		expect(
			screen.getByText("Resolved", { selector: "p.text-gray-400.text-sm" })
				.nextElementSibling,
		).toHaveTextContent("1");
		expect(
			screen.getByText("Critical", { selector: "p.text-gray-400.text-sm" })
				.nextElementSibling,
		).toHaveTextContent("1");
		expect(
			screen.getByRole("button", { name: "Acknowledge" }),
		).toBeInTheDocument();
		expect(screen.getAllByRole("button", { name: "Resolve" })).toHaveLength(2);

		fireEvent.change(screen.getByDisplayValue("All Status"), {
			target: { value: "acknowledged" },
		});
		expect(screen.queryByText("Payments API")).not.toBeInTheDocument();
		expect(screen.getByText("Billing Worker")).toBeInTheDocument();

		fireEvent.change(screen.getByPlaceholderText("Search incidents..."), {
			target: { value: "payments" },
		});
		expect(screen.getByText("No incidents found")).toBeInTheDocument();

		fireEvent.change(screen.getByDisplayValue("Acknowledged"), {
			target: { value: "all" },
		});
		fireEvent.change(screen.getByDisplayValue("All Severity"), {
			target: { value: "critical" },
		});
		fireEvent.change(screen.getByPlaceholderText("Search incidents..."), {
			target: { value: "payments" },
		});

		expect(screen.getByText("Payments API")).toBeInTheDocument();
		expect(screen.queryByText("Billing Worker")).not.toBeInTheDocument();
		expect(screen.getByText("Level 2")).toBeInTheDocument();
	});

	it("acknowledges and resolves incidents, then refetches data", async () => {
		render(<Incidents />, { wrapper: MemoryRouter });

		await screen.findByText("Payments API");

		fireEvent.click(screen.getByRole("button", { name: "Acknowledge" }));
		await waitFor(() => {
			expect(mockPost).toHaveBeenCalledWith("/incidents/inc-1/acknowledge");
		});

		fireEvent.click(screen.getAllByRole("button", { name: "Resolve" })[0]);
		await waitFor(() => {
			expect(mockPost).toHaveBeenCalledWith("/incidents/inc-1/resolve");
		});

		expect(mockGet.mock.calls.filter(([path]) => path === "/incidents?resolved_limit=200")).toHaveLength(3);
	});

	it("handles null payloads and non-Error failures", async () => {
		mockGet.mockResolvedValueOnce(null);
		render(<Incidents />, { wrapper: MemoryRouter });
		expect(await screen.findByText("No incidents found")).toBeInTheDocument();

		mockGet.mockRejectedValueOnce("offline");
		render(<Incidents />, { wrapper: MemoryRouter });
		expect(await screen.findByText("Failed to load incidents")).toBeInTheDocument();
	});

	it("reports acknowledge failures and searches by incident and soul ids", async () => {
		mockPost.mockRejectedValueOnce("nope");
		render(<Incidents />, { wrapper: MemoryRouter });
		await screen.findByText("Payments API");
		fireEvent.change(screen.getByPlaceholderText("Search incidents..."), { target: { value: "inc-1" } });
		expect(screen.getByText("Payments API")).toBeInTheDocument();
		fireEvent.change(screen.getByPlaceholderText("Search incidents..."), { target: { value: "soul-2" } });
		expect(screen.getByText("Billing Worker")).toBeInTheDocument();
		fireEvent.change(screen.getByPlaceholderText("Search incidents..."), { target: { value: "" } });
		fireEvent.click(screen.getByRole("button", { name: "Acknowledge" }));
		expect(await screen.findByText("Failed to acknowledge incident")).toBeInTheDocument();
	});

	it("shows fetch and action errors", async () => {
		mockGet.mockRejectedValueOnce(new Error("incidents unavailable"));
		render(<Incidents />, { wrapper: MemoryRouter });

		await waitFor(() => {
			expect(screen.getByText("incidents unavailable")).toBeInTheDocument();
		});

		mockGet.mockResolvedValue(incidents);
		mockPost.mockRejectedValueOnce(new Error("resolve failed"));
		render(<Incidents />, { wrapper: MemoryRouter });

		await screen.findByText("Payments API");
		fireEvent.click(screen.getAllByRole("button", { name: "Resolve" })[0]);

		await waitFor(() => {
			expect(screen.getByText("resolve failed")).toBeInTheDocument();
		});
	});

	it("shows the cause, the rule's name and how long it lasted, and links to the monitor", async () => {
		mockGet.mockImplementation((path: string) => Promise.resolve(path.startsWith("/rules")
			? { data: [{ id: "rule-3", name: "Any service down" }], pagination: { total: 1, offset: 0, limit: 100, has_more: false } }
			: [{ ...incidents[2], events: [{ message: "old" }, { message: "alert", judgment: { message: "HTTP 503, expected 200" } }] }]));
		render(<Incidents />, { wrapper: MemoryRouter });
		expect(await screen.findByText("HTTP 503, expected 200")).toBeInTheDocument();
		expect(await screen.findByText(/Any service down/)).toBeInTheDocument();
		expect(screen.getByText("Lasted:").parentElement).toHaveTextContent("30 min");
		expect(screen.getByRole("link", { name: "soul-3" })).toHaveAttribute("href", "/souls/soul-3");
	});

	it("says that older resolved incidents are not shown", async () => {
		mockGet.mockImplementation((path: string) =>
			Promise.resolve(path === "/incidents?resolved_limit=200" ? Array.from({ length: 200 }, (_, i) => ({ ...incidents[2], id: `old-${i}` })) : { data: [] }),
		);
		render(<MemoryRouter><Incidents /></MemoryRouter>);
		expect(await screen.findByText("200+")).toBeInTheDocument();
	});
});
