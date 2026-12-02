import { test, expect } from "@playwright/test";
import { firstRun, freshAccount, openAs, startOnboarding } from "../../onboarding";

test.describe("Onboarding: resume", () => {
  test.setTimeout(3 * 60_000);

  test("a reload returns to the step in progress with its data", async ({ browser }) => {
    const { token } = await freshAccount();
    const page = await openAs(browser, token);

    await startOnboarding(page);
    await page.getByRole("button", { name: "Deploy to AWS" }).click();
    const deploy = page.getByRole("heading", { name: "Test install of Kitchen Sink demo app" });
    await expect(deploy).toBeVisible({ timeout: 60000 });

    await page.reload();
    await page.waitForLoadState("domcontentloaded");
    await expect(deploy).toBeVisible({ timeout: 30000 });
    await expect(page.getByText("AWS region")).toBeVisible();

    await page.getByRole("button", { name: /Back/ }).click();
    await expect(page.getByRole("heading", { name: "Deploy your app to a customer's cloud" })).toBeVisible();

    const journey = await firstRun(token);
    expect(journey?.steps.find((s) => s.name === "start")?.complete).toBe(true);
    expect(journey?.steps.find((s) => s.name === "deploy")?.complete).toBe(false);
  });
});
