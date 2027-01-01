import { test, expect, type Page } from "@playwright/test";
import {
	type TestServer,
	authenticate,
	createTestAlertChannel,
	startTestServer,
} from "./helpers";

let server: TestServer;

test.beforeAll(async () => {
	server = await startTestServer();
});

test.afterAll(async () => {
	await server?.stop();
});

/**
 * Controls that reach past the visible area. On a phone, tables and tab bars
 * may scroll sideways, so only what no scrolling can reach is reported there.
 */
function cutOff(page: Page, allowScroll: boolean): Promise<string[]> {
	return page.evaluate((allowScroll) => {
		const found: string[] = [];
		for (const el of document.querySelectorAll("main button, main a, main th")) {
			const box = el.getBoundingClientRect();
			if (!box.width || !box.height || el.closest(".sr-only")) continue;
			let edge = window.innerWidth;
			for (let p = el.parentElement; p; p = p.parentElement) {
				const overflow = getComputedStyle(p).overflowX;
				// A page-wide scroll area is no excuse: only tables and tab bars are.
				if (/auto|scroll/.test(overflow) && p.tagName !== "MAIN" && allowScroll) {
					edge = Number.POSITIVE_INFINITY;
					break;
				}
				if (overflow !== "visible")
					edge = Math.min(edge, p.getBoundingClientRect().right);
			}
			if (box.right > edge + 2)
				found.push(
					`${el.getAttribute("aria-label") || el.textContent} (+${Math.round(box.right - edge)}px)`,
				);
		}
		return found;
	}, allowScroll);
}

test("every control is within reach on a laptop and a phone", async ({
	page,
}) => {
	const token = await authenticate(page, server);
	const create = async (path: string, data: object) => {
		const res = await page.context().request.post(`${server.baseURL}/api/v1/${path}`, {
			headers: { Authorization: `Bearer ${token}` },
			data,
		});
		expect(res.status(), await res.text()).toBe(201);
		return res.json();
	};
	const target = `${server.baseURL}/health?a=long-parameter-value-for-the-width-of-the-column`;
	const http = { method: "GET", valid_status: [200] };
	const soul = await create("souls", {
		name: "Payment service production cluster west",
		type: "http",
		target,
		weight: "5s",
		timeout: "2s",
		enabled: true,
		http,
	});
	const channel = await createTestAlertChannel(page, server, token, "Operations team webhook channel");
	await create("rules", {
		name: "Payment service production is down",
		enabled: true,
		scope: { type: "all" },
		conditions: [{ type: "consecutive_failures", threshold: 3 }],
		channels: [channel],
		severity: "critical",
	});
	await create("journeys", {
		name: "Checkout of a customer with a long name",
		weight: "5s",
		timeout: "2s",
		enabled: true,
		steps: [{ name: "Open", type: "http", target, timeout: "2s", http }],
	});
	await create("maintenance", {
		name: "Database upgrade for the payment service",
		soul_ids: [soul.id],
		start_time: "2040-06-01T10:00:00Z",
		end_time: "2040-06-01T12:00:00Z",
		enabled: true,
	});
	// A journey that ran shows its success rate next to its buttons.
	await expect
		.poll(async () => {
			const res = await page.context().request.get(`${server.baseURL}/api/v1/journeys`);
			return (await res.json())[0]?.last_status;
		}, { timeout: 15_000 })
		.toBe("passed");

	const pages: [string, string][] = [
		["/souls", "Pause Payment service"],
		[`/souls/${soul.id}`, "Pause"],
		["/alerts", "Edit rule"],
		["/journeys", "Delete journey"],
		["/maintenance", "Delete maintenance window"],
		["/reports", "Export checks of"],
	];
	const problems: string[] = [];
	for (const width of [1280, 390]) {
		await page.setViewportSize({ width, height: 900 });
		for (const [path, control] of pages) {
			await page.goto(`${server.baseURL}${path}`);
			await page.getByRole("button", { name: control }).first().waitFor({ timeout: 10_000 });
			for (const item of await cutOff(page, width < 768))
				problems.push(`${width}px ${path}: ${item}`);
		}
	}
	expect(problems).toEqual([]);
});
