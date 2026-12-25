import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { expect, test } from "@playwright/test";
import {
	filterExpectedE2EIssues,
	loginAndNavigate,
	startTestServer,
	type TestServer,
	trackRuntimeIssues,
} from "./helpers";

let server: TestServer;
let shop: Server;
let hook: Server;
let broken = false;
const sent: { message: string; soul_name: string; status: string }[] = [];
const url = (s: Server) => `http://127.0.0.1:${(s.address() as AddressInfo).port}`;

test.beforeAll(async () => {
	server = await startTestServer();
	shop = createServer((_req, res) => {
		res.statusCode = broken ? 500 : 200;
		res.end("{}");
	});
	hook = createServer((req, res) => {
		let body = "";
		req.on("data", (chunk) => (body += chunk));
		req.on("end", () => {
			sent.push(JSON.parse(body));
			res.end();
		});
	});
	for (const s of [shop, hook]) {
		await new Promise<void>((done) => s.listen(0, "127.0.0.1", done));
	}
});

test.afterAll(async () => {
	shop?.close();
	hook?.close();
	await server?.stop();
});

test("a failing journey notifies, opens an incident and recovers", async ({ page }) => {
	const issues = trackRuntimeIssues(page);
	await loginAndNavigate(page, server, "/journeys");
	const create = async (path: string, data: unknown) => {
		const res = await page.request.post(`${server.baseURL}/api/v1/${path}`, { data });
		expect(res.status(), await res.text()).toBe(201);
		return (await res.json()).id as string;
	};
	const channel = await create("channels", { name: "hook", type: "webhook", enabled: true, config: { url: url(hook) } });
	await create("rules", {
		name: "Anything down",
		enabled: true,
		auto_resolve: true,
		channels: [channel],
		conditions: [{ type: "consecutive_failures", threshold: 2 }],
	});
	await create("journeys", {
		name: "Sign in",
		enabled: true,
		weight: "1s",
		timeout: "5s",
		steps: [{ name: "Open shop", type: "http", target: url(shop), timeout: "2s" }],
	});

	broken = true;
	await expect.poll(() => sent.length, { timeout: 15_000 }).toBe(1);
	expect(sent[0]).toMatchObject({ soul_name: "Sign in", status: "dead" });
	expect(sent[0].message).toContain('Step "Open shop" failed');

	await page.goto(`${server.baseURL}/incidents`);
	await expect(page.getByText('Step "Open shop" failed', { exact: false })).toBeVisible();
	if (process.env.SHOT) await page.screenshot({ path: process.env.SHOT });
	await page.getByRole("link", { name: "Sign in", exact: true }).click();
	await expect(page).toHaveURL(/\/journeys$/);
	await expect(page.getByText("Failed", { exact: true }).first()).toBeVisible();

	broken = false;
	await expect.poll(() => sent.map((s) => s.status), { timeout: 15_000 }).toEqual(["dead", "alive"]);
	await page.goto(`${server.baseURL}/incidents`);
	await expect(page.getByText("resolved", { exact: true }).first()).toBeVisible();
	expect(filterExpectedE2EIssues(issues)).toEqual([]);
});
