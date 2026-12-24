import {
	act,
	cleanup,
	fireEvent,
	render,
	screen,
	waitFor,
} from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Souls } from "./Souls";

const mockFetchSouls = vi.fn();
const mockCreateSoul = vi.fn();
const mockRetryInitialCheck = vi.fn();
const mockUpdateSoul = vi.fn();
const mockDeleteSoul = vi.fn();

let mockSouls: Array<Record<string, unknown>> = [];
let mockInitialChecks: Record<string, "running" | "failed"> = {};

vi.mock("../stores/soulStore", () => ({
	useSoulStore: () => ({
		souls: mockSouls,
		initialChecks: mockInitialChecks,
		fetchSouls: mockFetchSouls,
		createSoul: mockCreateSoul,
		retryInitialCheck: mockRetryInitialCheck,
		updateSoul: mockUpdateSoul,
		deleteSoul: mockDeleteSoul,
	}),
}));

function renderSouls() {
	render(
		<MemoryRouter>
			<Souls />
		</MemoryRouter>,
	);
}

describe("Souls page", () => {
	beforeEach(() => {
		vi.clearAllMocks();
		Object.defineProperty(window, "confirm", {
			value: vi.fn(() => true),
			configurable: true,
		});
		Object.defineProperty(window, "alert", {
			value: vi.fn(),
			configurable: true,
		});
		mockFetchSouls.mockResolvedValue(undefined);
		mockCreateSoul.mockResolvedValue({
			id: "soul-1",
			name: "DNS Check",
			type: "dns",
			target: "example.com",
			enabled: true,
			weight: 60,
			timeout: 10,
		});
		mockUpdateSoul.mockResolvedValue(undefined);
		mockDeleteSoul.mockResolvedValue(undefined);
		mockRetryInitialCheck.mockResolvedValue(undefined);
		mockInitialChecks = {};
		mockSouls = [];
	});

	it("changes target hints and protocol fields when the soul type changes", () => {
		renderSouls();

		fireEvent.click(screen.getByRole("button", { name: /add monitor/i }));

		expect(screen.getByLabelText("HTTP URL")).toHaveAttribute(
			"placeholder",
			"https://api.example.com/health",
		);
		expect(screen.getByLabelText("HTTP Method")).toBeInTheDocument();

		fireEvent.change(screen.getByLabelText("Monitor type"), {
			target: { value: "dns" },
		});

		expect(screen.getByLabelText("DNS Name")).toHaveAttribute(
			"placeholder",
			"example.com",
		);
		expect(screen.getByLabelText("DNS Record Type")).toBeInTheDocument();
		expect(screen.queryByLabelText("HTTP Method")).not.toBeInTheDocument();

		fireEvent.change(screen.getByLabelText("Monitor type"), {
			target: { value: "tcp" },
		});

		expect(screen.getByLabelText("TCP Host and Port")).toHaveAttribute(
			"placeholder",
			"api.example.com:443",
		);
		expect(screen.getByLabelText("Expected Banner Regex")).toBeInTheDocument();
		expect(screen.queryByLabelText("DNS Record Type")).not.toBeInTheDocument();
	});

	it("submits a DNS soul with DNS-specific config instead of HTTP config", async () => {
		renderSouls();

		fireEvent.click(screen.getByRole("button", { name: /add monitor/i }));

		fireEvent.change(screen.getByPlaceholderText("e.g., Production API"), {
			target: { value: "DNS Check" },
		});
		fireEvent.change(screen.getByLabelText("Monitor type"), {
			target: { value: "dns" },
		});
		fireEvent.change(screen.getByLabelText("DNS Name"), {
			target: { value: "example.com" },
		});
		fireEvent.change(screen.getByLabelText("DNS Record Type"), {
			target: { value: "AAAA" },
		});
		fireEvent.change(screen.getByLabelText("Expected DNS Values"), {
			target: { value: "2001:db8::1" },
		});

		fireEvent.click(screen.getByRole("button", { name: /create monitor/i }));

		await waitFor(() => {
			expect(mockCreateSoul).toHaveBeenCalledWith(
				expect.objectContaining({
					name: "DNS Check",
					type: "dns",
					target: "example.com",
					dns: {
						record_type: "AAAA",
						expected: ["2001:db8::1"],
					},
				}),
			);
		});

		expect(mockCreateSoul.mock.calls[0][0]).not.toHaveProperty("http");
	});

	it("renders list and grid views, filters souls, and supports retry/toggle/delete actions", async () => {
		mockSouls = [
			{
				id: "soul-1",
				name: "Payments API",
				type: "http",
				target: "https://payments.example.com",
				enabled: true,
				status: "healthy",
				latency: 80,
				tags: ["prod"],
			},
			{
				id: "soul-2",
				name: "Billing Worker",
				type: "tcp",
				target: "billing.internal:443",
				enabled: false,
				status: "unhealthy",
				tags: [],
			},
			{
				id: "soul-3",
				name: "DNS Edge",
				type: "dns",
				target: "example.com",
				enabled: true,
				status: "unknown",
				tags: [],
			},
		];
		mockInitialChecks = { "soul-2": "failed", "soul-3": "running" };

		renderSouls();
		expect(await screen.findByText("Payments API")).toBeInTheDocument();
		expect(screen.getByText("Check failed")).toBeInTheDocument();
		expect(screen.getByText("Checking")).toBeInTheDocument();

		fireEvent.change(
			screen.getByPlaceholderText("Search monitors by name or target..."),
			{ target: { value: "payments" } },
		);
		expect(screen.getByText("Payments API")).toBeInTheDocument();
		expect(screen.queryByText("Billing Worker")).not.toBeInTheDocument();

		fireEvent.change(screen.getByDisplayValue("All Monitors"), {
			target: { value: "issues" },
		});
		expect(screen.queryByText("Payments API")).not.toBeInTheDocument();
		expect(
			screen.getByText("No monitors match your search"),
		).toBeInTheDocument();

		fireEvent.change(
			screen.getByPlaceholderText("Search monitors by name or target..."),
			{ target: { value: "" } },
		);

		fireEvent.click(screen.getByLabelText("Grid view"));
		expect(
			screen.getByLabelText(/retry initial check for billing worker/i),
		).toBeInTheDocument();
		fireEvent.click(
			screen.getByLabelText(/retry initial check for billing worker/i),
		);
		expect(mockRetryInitialCheck).toHaveBeenCalledWith("soul-2");

		fireEvent.click(screen.getByLabelText(/resume billing worker/i));
		await waitFor(() =>
			expect(mockUpdateSoul).toHaveBeenCalledWith("soul-2", { enabled: true }),
		);
	});

	it("shows both empty states and clears filters", () => {
		renderSouls();
		expect(screen.getByText("No monitors yet")).toBeInTheDocument();
		fireEvent.click(screen.getByRole("button", { name: /add first monitor/i }));
		fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });

		cleanup();
		mockSouls = [
			{
				id: "soul-1",
				name: "Payments API",
				type: "http",
				target: "https://payments.example.com",
				enabled: true,
				status: "healthy",
				tags: [],
			},
		];
		renderSouls();
		fireEvent.change(
			screen.getByPlaceholderText("Search monitors by name or target..."),
			{ target: { value: "zzz" } },
		);
		expect(
			screen.getByText("No monitors match your search"),
		).toBeInTheDocument();
		fireEvent.click(screen.getByRole("button", { name: /clear filters/i }));
		expect(screen.getByText("Payments API")).toBeInTheDocument();
	});

	it("validates create fields and clears individual errors while editing", () => {
		renderSouls();
		fireEvent.click(screen.getByRole("button", { name: /add monitor/i }));
		const name = screen.getByPlaceholderText("e.g., Production API");
		const target = screen.getByTestId("soul-target");
		fireEvent.change(name, { target: { value: "x" } });
		fireEvent.change(target, { target: { value: "ftp://example.com" } });
		fireEvent.click(screen.getByRole("button", { name: /create monitor/i }));
		expect(screen.getByText("Name must be at least 2 characters")).toBeInTheDocument();
		expect(screen.getByText(/HTTP target must start/)).toBeInTheDocument();
		fireEvent.change(name, { target: { value: "API" } });
		fireEvent.change(target, { target: { value: "https://example.com" } });
		expect(screen.queryByText("Name must be at least 2 characters")).not.toBeInTheDocument();
		fireEvent.change(name, { target: { value: "" } });
		fireEvent.change(target, { target: { value: "" } });
		fireEvent.submit(name.closest("form")!);
		expect(screen.getByText("Name is required")).toBeInTheDocument();
		expect(screen.getByText("Target is required")).toBeInTheDocument();
		fireEvent.click(screen.getByLabelText("Close dialog"));
	});

	it.each([
		[new Error("create failed"), "Failed to create monitor: create failed"],
		["bad create", "Failed to create monitor: Unknown error"],
	])("reports create failures %#", async (reason, expected) => {
		mockCreateSoul.mockRejectedValueOnce(reason);
		renderSouls();
		fireEvent.click(screen.getByRole("button", { name: /add monitor/i }));
		fireEvent.change(screen.getByPlaceholderText("e.g., Production API"), { target: { value: "API" } });
		fireEvent.change(screen.getByTestId("soul-target"), { target: { value: "https://example.com" } });
		// Interval and timeout: the last number inputs outside the Advanced disclosure.
		const numericInputs = Array.from(screen.getByRole("dialog").querySelectorAll<HTMLInputElement>('input[type="number"]')).filter((input) => !input.closest('[data-testid="soul-advanced"]'));
		fireEvent.change(numericInputs[numericInputs.length - 2], { target: { value: "30" } });
		fireEvent.change(numericInputs[numericInputs.length - 1], { target: { value: "5" } });
		fireEvent.click(screen.getByLabelText("Enable monitoring immediately"));
		fireEvent.click(screen.getByRole("button", { name: /create monitor/i }));
		await waitFor(() => expect(window.alert).toHaveBeenCalledWith(expected));
	});

	it("refreshes and handles delete and toggle success, cancellation, and failures", async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		mockSouls = [{ id: "soul-1", name: "API", type: "http", target: "https://api", enabled: true, status: "unhealthy", latency: 1500 }];
		renderSouls();
		fireEvent.click(screen.getByLabelText("Refresh monitors"));
		await waitFor(() => expect(mockFetchSouls).toHaveBeenCalledTimes(2));
		// Click delete → dialog opens
		fireEvent.click(screen.getByLabelText(/delete monitor api/i));
		await waitFor(() => {
			expect(screen.getByRole('dialog')).toBeInTheDocument()
		})
		// Cancel the dialog
		fireEvent.click(screen.getByText('Cancel'))
		await waitFor(() => {
			expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
		})
		expect(mockDeleteSoul).not.toHaveBeenCalled()
		// Click delete again → confirm this time
		mockDeleteSoul.mockRejectedValueOnce(new Error("delete failed"));
		fireEvent.click(screen.getByLabelText(/delete monitor api/i));
		await waitFor(() => {
			expect(screen.getByRole('dialog')).toBeInTheDocument()
		})
		fireEvent.click(screen.getByRole('button', { name: /confirm/i }))
		await waitFor(() => expect(window.alert).toHaveBeenCalledWith("Failed to delete monitor: delete failed"));
		mockUpdateSoul.mockRejectedValueOnce("toggle failed");
		fireEvent.click(screen.getByLabelText(/pause api/i));
		await waitFor(() => expect(window.alert).toHaveBeenCalledWith("Failed to update monitor: Unknown error"));
		await act(async () => { await vi.runAllTimersAsync(); });
		vi.useRealTimers();
	});

	it("covers every filter and list/grid action with fallback soul metadata", async () => {
		mockSouls = [
			{ id: "1", name: "", type: "custom", target: "fallback", enabled: true, tags: undefined, latency: 50 },
			{ id: "2", name: "TCP", type: "tcp", target: "host:1", enabled: false, status: "unhealthy", tags: ["a", "b", "c"] },
		];
		mockInitialChecks = { "2": "failed" };
		renderSouls();
		for (const value of ["enabled", "disabled", "http", "tcp", "issues", "all"]) {
			fireEvent.change(screen.getByRole("combobox"), { target: { value } });
		}
		fireEvent.click(screen.getByLabelText(/retry initial check for tcp/i));
		expect(mockRetryInitialCheck).toHaveBeenCalledWith("2");
		fireEvent.click(screen.getByLabelText("Grid view"));
		fireEvent.click(screen.getByLabelText("List view"));
		fireEvent.click(screen.getByLabelText("Grid view"));
		fireEvent.click(screen.getByLabelText(/delete monitor fallback/i));
		// ConfirmDialog should appear — click the confirm button
		await waitFor(() => {
			expect(screen.getByRole('dialog')).toBeInTheDocument()
		})
		fireEvent.click(screen.getByRole('button', { name: /confirm/i }))
		await waitFor(() => expect(mockDeleteSoul).toHaveBeenCalledWith("1"));
		fireEvent.click(screen.getByRole("button", { name: /add monitor/i }));
		fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
		expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
	});
});
