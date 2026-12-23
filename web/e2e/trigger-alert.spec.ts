import { test, expect } from "@playwright/test";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import {
	type TestServer,
	startTestServer,
	trackRuntimeIssues,
	filterExpectedE2EIssues,
	authenticate,
	waitForIncident,
} from "./helpers";

let server: TestServer;
let receiver: Server;
let receiverURL: string;
let targetURL: string;
let targetHealthy = false;
const deliveries: Array<{ soul_id?: string; status?: string }> = [];

test.beforeAll(async () => {
	receiver = createServer((request, response) => {
		if (request.url === "/target") {
			response.writeHead(targetHealthy ? 200 : 503).end();
			return;
		}
		let body = "";
		request.setEncoding("utf8");
		request.on("data", (chunk: string) => { body += chunk; });
		request.on("end", () => {
			try {
				deliveries.push(JSON.parse(body));
				response.writeHead(204).end();
			} catch {
				response.writeHead(400).end();
			}
		});
	});
	await new Promise<void>((resolve) => receiver.listen(0, "127.0.0.1", resolve));
	receiverURL = `http://127.0.0.1:${(receiver.address() as AddressInfo).port}/hook`;
	targetURL = `http://127.0.0.1:${(receiver.address() as AddressInfo).port}/target`;
	server = await startTestServer();
});

test.afterAll(async () => {
	await server?.stop();
	if (receiver?.listening) {
		await new Promise<void>((resolve, reject) => receiver.close((error) => error ? reject(error) : resolve()));
	}
});

// ---------------------------------------------------------------------------
// Journey: Trigger Alert
// Creates a soul targeting a dead endpoint, attaches a consecutive-failure
// rule (with a channel, as rule validation requires), and waits for an
// incident to surface on the Incidents page.
//
// Setup (soul + channel + rule) uses the API directly because the
// timing-critical part is the probe-engine → alert-engine → incident
// pipeline. Verification is done through the real Incidents UI.
// ---------------------------------------------------------------------------

const SOUL_NAME = "Alert Trigger Soul";

test.describe("Trigger Alert journey", () => {
	test("probe failures create an incident visible in the UI", async ({
		page,
	}) => {
		test.setTimeout(90_000);
		const issues = trackRuntimeIssues(page);

		// --- API setup: create channel + soul + rule ---
		const token = await authenticate(page, server);
		const headers = { Authorization: `Bearer ${token}` };

		// Rule validation requires at least one channel — create one first.
		const channelRes = await page.context().request.post(
			`${server.baseURL}/api/v1/channels`,
			{ headers, data: { name: "E2E webhook", type: "webhook", enabled: true, config: { url: receiverURL } } },
		);
		expect(channelRes.status()).toBe(201);
		const channelId = (await channelRes.json()).id;

		const testRes = await page.context().request.post(
			`${server.baseURL}/api/v1/channels/${channelId}/test`, { headers },
		);
		expect(testRes.status()).toBe(200);
		await expect.poll(() => deliveries.length).toBeGreaterThan(0);

		// Create a soul with a short interval so failures accumulate fast.
		const soulRes = await page.context().request.post(
			`${server.baseURL}/api/v1/souls`,
			{
				headers,
				data: {
					name: SOUL_NAME,
					type: "http",
					target: targetURL,
					enabled: true,
					weight: "5s",
					timeout: "3s",
					http: { method: "GET", valid_status: [200] },
				},
			},
		);
		expect(soulRes.status()).toBe(201);
		const soul = await soulRes.json();

		// Create a rule scoped to this soul that fires after 2 failures.
		const ruleRes = await page.context().request.post(
			`${server.baseURL}/api/v1/rules`,
			{
				headers,
				data: {
					name: "E2E Alert Rule",
					enabled: true,
					severity: "critical",
					auto_resolve: true,
					scope: {
						type: "specific",
						soul_ids: [soul.id],
					},
					conditions: [
						{
							type: "consecutive_failures",
							threshold: 2,
						},
					],
					channels: [channelId],
				},
			},
		);
		expect(ruleRes.status()).toBe(201);

		// --- Poll the API until the incident exists, then load the UI ---
		// The Incidents page fetches only on mount (no auto-refresh), so we
		// must wait for the incident to exist before navigating.
		await waitForIncident(page, server, token, soul.id);
		await expect.poll(
			() => deliveries.some((event) => event.soul_id === soul.id && event.status === "dead"),
			{ timeout: 15_000 },
		).toBe(true);

		await page.goto(`${server.baseURL}/incidents`);
		await page.getByText("Leave the Temple").waitFor({ timeout: 10_000 });

		// The incident should now be visible on the page.
		await expect(page.getByText(SOUL_NAME).first()).toBeVisible({
			timeout: 10_000,
		});

		targetHealthy = true;
		await expect.poll(
			() => deliveries.some((event) => event.soul_id === soul.id && event.status === "alive"),
			{ timeout: 40_000 },
		).toBe(true);
		await expect.poll(async () => {
			const response = await page.context().request.get(`${server.baseURL}/api/v1/incidents`, { headers });
			const incidents = await response.json();
			return incidents.some((incident: { soul_id: string; status: string }) =>
				incident.soul_id === soul.id && incident.status === "resolved");
		}, { timeout: 10_000 }).toBe(true);

		expect(filterExpectedE2EIssues(issues)).toEqual([]);
	});
});
