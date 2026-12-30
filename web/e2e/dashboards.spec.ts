import { expect, type Page, test } from "@playwright/test";
import {
	filterExpectedE2EIssues,
	loginAndNavigate,
	startTestServer,
	type TestServer,
	trackRuntimeIssues,
} from "./helpers";

let server: TestServer;
test.beforeAll(async () => {
	server = await startTestServer();
});
test.afterAll(async () => {
	await server?.stop();
});

const shot = async (page: Page, name: string) => {
	if (process.env.OUT) await page.screenshot({ path: `${process.env.OUT}/${name}.png`, fullPage: true });
};

test("a dashboard is built, edited and read without typing a query", async ({ page }) => {
	const issues = trackRuntimeIssues(page);
	await loginAndNavigate(page, server, "/dashboards");
	for (const [name, target] of [["Panel", server.baseURL], ["Broken", "http://127.0.0.1:9"]]) {
		const res = await page.request.post(`${server.baseURL}/api/v1/souls`, {
			data: {
				name, type: "http", target, enabled: true, weight: "1s", timeout: "2s",
				http: { method: "GET", valid_status: [200], headers: { "X-Key": "do-not-show-me" } },
			},
		});
		expect(res.status(), await res.text()).toBe(201);
	}
	await page.waitForTimeout(3000);

	await page.getByRole("link", { name: "New Dashboard" }).click();
	await page.getByLabel("Name").fill("Team");
	await page.getByRole("button", { name: "Create Dashboard" }).click();
	await page.getByRole("button", { name: "Add Your First Widget" }).click();
	const form = page.getByRole("form", { name: "Add widget" });
	const add = async (show: string, more: Record<string, string> = {}) => {
		if (!(await form.isVisible())) await page.getByRole("button", { name: "Add Widget" }).click();
		await form.getByLabel("Show").selectOption(show);
		for (const [label, value] of Object.entries(more)) await form.getByLabel(label).selectOption(value);
		await form.getByRole("button", { name: "Add Widget" }).click();
		await expect(form).toBeHidden();
	};
	await add("Uptime", { Monitor: "Panel", Size: "Small" });
	await add("Uptime", { Monitor: "Broken", Size: "Small" });
	await add("Monitors down", { Size: "Small" });
	await add("Open incidents", { Size: "Small" });
	await add("Response time", { Period: "Last hour" });
	await add("Passed and failed checks", { Period: "Last hour" });
	await add("Monitors by status");
	await add("List of monitors");
	await page.getByRole("button", { name: "Done Editing" }).click();

	await expect(page.getByRole("img", { name: "Uptime: Panel: 100%" })).toBeVisible();
	await expect(page.getByRole("img", { name: "Uptime: Broken: 0%" })).toBeVisible();
	await expect(page.getByRole("region", { name: "Monitors down" })).toContainText("1");
	const list = page.getByRole("region", { name: "List of monitors" });
	await expect(list.getByRole("row").nth(1)).toContainText("Broken");
	await expect(list.getByRole("row").nth(1)).toContainText("Down");
	await shot(page, "dash");

	await page.getByRole("button", { name: "Edit", exact: true }).click();
	await page.getByRole("button", { name: "Edit Monitors down" }).click();
	await page.getByRole("form", { name: "Edit widget" }).getByLabel("Title").fill("Trouble");
	await page.getByRole("button", { name: "Save Widget" }).click();
	await page.getByRole("button", { name: "Move Trouble earlier" }).click();
	await expect(page.getByRole("region").nth(1)).toHaveAccessibleName("Trouble");
	await page.getByRole("button", { name: "Delete Open incidents" }).click();
	await expect(page.getByRole("region", { name: "Open incidents" })).toHaveCount(0);
	await shot(page, "edit");
	await page.reload();
	await expect(page.getByRole("region").nth(1)).toHaveAccessibleName("Trouble");
	await expect(page.getByRole("region")).toHaveCount(7);

	await page.setViewportSize({ width: 390, height: 900 });
	await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
	await shot(page, "phone");
	expect(filterExpectedE2EIssues(issues)).toEqual([]);
});

test("every template opens with working widgets", async ({ page }) => {
	await loginAndNavigate(page, server, "/dashboards");
	const templates = await (await page.request.get(`${server.baseURL}/api/v1/dashboards/templates`)).json();
	expect(templates.length).toBeGreaterThan(0);
	for (const template of templates) {
		await page.goto(`${server.baseURL}/dashboards/new`);
		await page.getByLabel("Start with").selectOption(template.id);
		await page.getByRole("button", { name: "Create Dashboard" }).click();
		await expect(page.getByRole("heading", { name: template.name })).toBeVisible();
		await expect(page.getByRole("region")).toHaveCount(template.widgets.length);
		await expect(page.getByRole("status", { name: "Loading widget" })).toHaveCount(0);
		await expect(page.getByRole("alert")).toHaveCount(0);
		await shot(page, template.id);
	}
});
