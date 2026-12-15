import type { Page } from "@playwright/test";
import { test, expect, authHeaders, inviteMember, pickComboboxValue, sessionAs } from "./helpers";

// A person's own date and time format and time zone: saved from Settings, they
// apply to the dates on other pages at once. The person is a fresh member, so the choice
// touches nobody another test signs in as. The organization default is
// tenant-wide and shared by every parallel test, so its card is covered by the
// Go integration test (internal/datetimeformat) instead of here.

const API = "";

test.describe("Date and time format", () => {
  let created: { userId: number; ownerHeaders: Record<string, string> } | undefined;
  test.afterEach(async ({ request }) => {
    if (!created) return;
    await request.delete(`${API}/api/members/${created.userId}`, { headers: created.ownerHeaders }).catch(() => {});
    created = undefined;
  });

  const saved = (page: Page) =>
    page.waitForResponse(r => r.url().endsWith("/api/datetime-format/me") && r.request().method() === "PUT");

  async function pick(page: Page, field: "date" | "time" | "zone", value: string) {
    const [res] = await Promise.all([saved(page), pickComboboxValue(page, `my-datetime-format-${field}`, value)]);
    expect(res.ok(), `save ${field} format: ${res.status()}`).toBe(true);
  }

  test("a person's own choice applies across the app", async ({ page, browser }, testInfo) => {
    // Its job is the member's four page loads (Settings, the Team list, its
    // accepted invites, Settings again) and four saves.
    test.slow();
    // The owner's stored session: no page load just to read it.
    const ownerHeaders = await authHeaders(page);
    const email = `dtf-${testInfo.workerIndex}-${Date.now()}@test.com`;
    // Admin, so the member list (with its Joined dates) is theirs to see.
    const { userId } = await inviteMember(page, email, "admin");
    created = { userId, ownerHeaders };

    const me = await sessionAs(browser, email);
    await me.page.goto("/settings");
    const card = me.page.getByTestId("my-datetime-format");
    await expect(card).toBeVisible();

    await pick(me.page, "date", "dmy");
    await pick(me.page, "time", "24h");
    // A named zone, so the summary reads the same in any browser zone.
    await pick(me.page, "zone", "Asia/Tokyo");
    // The card's sample is 15 September, 17:30, then the chosen zone.
    await expect(me.page.getByTestId("my-datetime-format-summary")).toHaveText("e.g. 15/09/2026 17:30 · Tokyo GMT+9");

    // Another page: the member's own Joined date reads day first.
    // Today in the chosen zone, which can be a day ahead of the runner's.
    const today = new Intl.DateTimeFormat("en-GB", { timeZone: "Asia/Tokyo", day: "2-digit", month: "2-digit", year: "numeric" }).format(new Date());
    await me.page.goto(`/org/people/team?q=${encodeURIComponent(email)}`);
    // The email is this test's own, so no other worker's row can match.
    const row = me.page.getByTestId(`member-row-${userId}`);
    await expect(row).toContainText(today);
    // The accepted invite carries today's date too.
    await me.page.goto(`/org/people/team?status=accepted&q=${encodeURIComponent(email)}`);
    await expect(me.page.getByTestId("accepted-invites").getByRole("row").filter({ hasText: email })).toContainText(today);

    // Year first, then back to the organization's default: the choice is cleared.
    await me.page.goto("/settings");
    await pick(me.page, "date", "ymd");
    await expect(me.page.getByTestId("my-datetime-format-summary")).toHaveText("e.g. 2026-09-15 17:30 · Tokyo GMT+9");
    await pick(me.page, "date", "org");
    await pick(me.page, "time", "org");
    await pick(me.page, "zone", "org");
    const res = await me.page.request.get(`${API}/api/datetime-format`, { headers: await authHeaders(me.page) });
    expect(res.ok()).toBe(true);
    const body = await res.json();
    expect(body.data.user).toEqual({ date_format: null, time_format: null, time_zone: null });
  });
});
