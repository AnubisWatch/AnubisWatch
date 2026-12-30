import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { expect, test } from "@playwright/test";
import { filterExpectedE2EIssues, loginAndNavigate, startTestServer, type TestServer, trackRuntimeIssues } from "./helpers";

let server: TestServer;
let accept = false;
const sent: string[] = [];
const hook = createServer((req, res) => {
	let body = "";
	req.on("data", (chunk) => (body += chunk));
	req.on("end", () => {
		if (accept) sent.push(JSON.parse(body).status);
		res.statusCode = accept ? 200 : 503;
		res.end();
	});
});

test.beforeAll(async () => {
	server = await startTestServer();
	await new Promise<void>((done) => hook.listen(0, "127.0.0.1", done));
});

test.afterAll(async () => {
	hook.close();
	await server?.stop();
});

test("a channel that refuses notifications is shown, and gets them once it is back", async ({ page }) => {
	const issues = trackRuntimeIssues(page);
	await loginAndNavigate(page, server, "/alerts");
	const create = async (path: string, data: unknown) => {
		const res = await page.request.post(`${server.baseURL}/api/v1/${path}`, { data });
		expect(res.status(), await res.text()).toBe(201);
		return (await res.json()).id as string;
	};
	const url = `http://127.0.0.1:${(hook.address() as AddressInfo).port}/secret-path`;
	const channel = await create("channels", { name: "Ops hook", type: "webhook", enabled: true, config: { url } });
	await create("rules", {
		name: "Anything down",
		enabled: true,
		channels: [channel],
		conditions: [{ type: "consecutive_failures", threshold: 1 }],
	});
	const monitor = await create("souls", { name: "shop", type: "tcp", target: "127.0.0.1:1", enabled: true, weight: "2s", timeout: "1s" });
	await expect
		.poll(async () => (await (await page.request.get(`${server.baseURL}/api/v1/channels`)).json()).data[0].delivery?.failing_since, { timeout: 15_000 })
		.toBeTruthy();

	await page.goto(`${server.baseURL}/`);
	await expect(page.getByText("1 channel not delivering")).toBeVisible();
	await page.goto(`${server.baseURL}/alerts`);
	await expect(page.getByRole("alert")).toContainText("Channel Ops hook does not accept notifications.");
	await page.getByRole("button", { name: "Show channel" }).click();
	await expect(page.getByText(/Not accepted since .*: answered with HTTP 503/)).toBeVisible();
	await expect(page.getByText(/1 notification waiting/)).toBeVisible();
	await expect(page.getByText("secret-path")).toHaveCount(0);
	if (process.env.SHOT) await page.screenshot({ path: process.env.SHOT });

	accept = true;
	await expect.poll(() => sent, { timeout: 40_000 }).toEqual(["dead"]);
	await page.reload();
	await page.getByRole("tab", { name: /Channels/ }).click();
	await expect(page.getByText("Ops hook")).toBeVisible();
	await expect(page.getByText("Not delivering")).toHaveCount(0);

	// Deleting the monitor closes what it left open.
	expect((await page.request.delete(`${server.baseURL}/api/v1/souls/${monitor}`)).status()).toBe(204);
	await page.goto(`${server.baseURL}/incidents`);
	await expect(page.getByText("because the monitor was deleted")).toBeVisible();
	if (process.env.SHOT) await page.screenshot({ path: `${process.env.SHOT}.incident.png` });
	expect(filterExpectedE2EIssues(issues)).toEqual([]);
});
