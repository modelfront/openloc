import { test, expect, Page } from "@playwright/test";
import { backgroundAndBehind, getSeedProjectId, login } from "./helpers";

// Appearance / palettes: selecting a palette applies + persists, and
// creating a custom palette saves it and makes it active. The preference is
// per-user, so each test resets to a known-clean slate (defaults, no custom
// palettes) before AND after — the tests must not depend on, or leak, DB state.
// Appearance is a single per-user row, so these tests mutate shared state and
// must not run in parallel with each other (workers would clobber the row).
test.describe.configure({ mode: "serial" });

// Automatic event themes off: the tests pick an event theme by hand where they
// need one, and give the same result on any date.
const CLEAN = { light_palette: "paper", dark_palette: "dim", event_palette: "", event_auto: false, event_auto_off: "", custom_palettes: [] };

async function resetAppearance(page: Page) {
  const token = await page.evaluate(() => localStorage.getItem("token"));
  if (!token) return;
  const res = await page.request.put("/api/appearance", {
    headers: { Authorization: `Bearer ${token}` },
    data: CLEAN,
  });
  expect(res.ok()).toBe(true);
}

test.describe("Appearance palettes", () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
    // Clean slate first, then a full navigation so the app mounts with it.
    await resetAppearance(page);
    await page.goto("/settings");
    await expect(
      page.getByRole("heading", { name: /^appearance$/i })
    ).toBeVisible();
    // Force dark mode so the dark palette is the one actively rendered.
    await page.getByRole("radio", { name: /^dark$/i }).click();
  });

  test.afterEach(async ({ page }) => {
    await resetAppearance(page);
  });

  test("selecting a dark palette applies it and it persists across reload", async ({
    page,
  }) => {
    const saved = page.waitForResponse(
      (r) => r.url().includes("/api/appearance") && r.request().method() === "PUT"
    );
    await page.getByTestId("palette-black-true").click();
    expect((await saved).ok()).toBe(true);

    // True black → the page background is pure black.
    await expect
      .poll(() =>
        page.evaluate(() => getComputedStyle(document.body).backgroundColor)
      )
      .toBe("rgb(0, 0, 0)");

    // The palette survives a reload. Two things on this page load at different
    // times: the background colour is read from localStorage, so it is correct
    // straight away, while the palette cards are drawn only after the appearance
    // GET comes back. Wait for that request, or the last check can run before
    // the cards exist when the machine is busy.
    const reloaded = page.waitForResponse(
      (r) => r.url().includes("/api/appearance") && r.request().method() === "GET"
    );
    await page.reload();
    await reloaded;
    await expect
      .poll(() =>
        page.evaluate(() => getComputedStyle(document.body).backgroundColor)
      )
      .toBe("rgb(0, 0, 0)");
    await expect(page.getByTestId("palette-black-true")).toHaveAttribute(
      "data-selected",
      "true"
    );
  });

  test("creating a custom palette saves it and makes it active", async ({
    page,
  }) => {
    // Open the Dark group's "New palette" (first one on the page).
    await page.getByRole("button", { name: /new palette/i }).first().click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toBeVisible();

    await dialog.getByPlaceholder("My palette").fill("E2E Custom");
    // Give it a distinctive page background we can assert on.
    await dialog.getByTestId("palette-hex-bg").fill("#123456");

    const saved = page.waitForResponse(
      (r) => r.url().includes("/api/appearance") && r.request().method() === "PUT"
    );
    await dialog.getByRole("button", { name: /^create$/i }).click();
    expect((await saved).ok()).toBe(true);

    // A new custom card appears, is labelled, and its background is applied live.
    const customCard = page.locator('[data-testid^="palette-custom-"]').first();
    await expect(customCard).toBeVisible();
    await expect(customCard).toContainText("E2E Custom");
    await expect
      .poll(() =>
        page.evaluate(() =>
          document.documentElement.style.getPropertyValue("--background")
        )
      )
      .toBe("#123456");
  });
});

// Every built-in palette, rendered in its own mode. An event theme is saved
// as the event palette with the theme setting on the other mode: its own mode
// must win.
const BUILTIN_PALETTES = [
  { id: "paper", mode: "light", event: false },
  { id: "light-default", mode: "light", event: false },
  { id: "mist", mode: "light", event: false },
  { id: "dim", mode: "dark", event: false },
  { id: "black-true", mode: "dark", event: false },
  { id: "graphite", mode: "dark", event: false },
  { id: "eltiemeso", mode: "light", event: true },
  { id: "new-year", mode: "dark", event: true },
  { id: "halloween", mode: "dark", event: true },
] as const;
const slotFor = (p: (typeof BUILTIN_PALETTES)[number]) =>
  p.event ? "event_palette" : p.mode === "light" ? "light_palette" : "dark_palette";
const otherMode = (mode: "light" | "dark") => (mode === "light" ? "dark" : "light");

test.describe("Surfaces stand apart from what is behind them", () => {
  test.afterEach(async ({ page }) => {
    await resetAppearance(page);
  });

  for (const p of BUILTIN_PALETTES) {
    test(`cards and the rows inside them each differ from what is behind them (${p.id}, ${p.mode})`, async ({ page }) => {
      await login(page);
      const token = await page.evaluate(() => localStorage.getItem("token"));
      const headers = { Authorization: `Bearer ${token}` };
      const projectId = await getSeedProjectId(page);

      const res = await page.request.put("/api/appearance", {
        headers,
        data: { ...CLEAN, [slotFor(p)]: p.id },
      });
      expect(res.ok()).toBe(true);
      await page.evaluate(mode => localStorage.setItem("openloc-theme", mode), p.event ? otherMode(p.mode) : p.mode);
      // The palette cache in localStorage is written when the appearance GET returns.
      const loaded = page.waitForResponse(r => r.url().endsWith("/api/appearance") && r.request().method() === "GET");
      await page.goto("/org/settings");
      await loaded;
      const card = page.locator("section").filter({ has: page.getByRole("heading", { name: "Analysis bands" }) });
      await expect(card).toBeVisible();
      await expect(page.locator("html")).toHaveClass(new RegExp(`\\b${p.mode}\\b`));

      await expect.poll(async () => {
        const shades = await backgroundAndBehind(card);
        return shades.self !== shades.behind;
      }).toBe(true);

      // A row inside a card: the files table's `bg-muted` header row on its
      // `bg-card` box.
      await page.goto(`/projects/${projectId}/files`);
      const tableHeader = page.locator("thead tr").first();
      await expect(tableHeader).toBeVisible();
      const headerShades = await backgroundAndBehind(tableHeader);
      const sitsOnCard = await tableHeader.evaluate((el) => {
        for (let p = el.parentElement; p; p = p.parentElement) {
          const bg = getComputedStyle(p).backgroundColor;
          if (bg !== "rgba(0, 0, 0, 0)" && bg !== "transparent") return p.classList.contains("bg-card");
        }
        return false;
      });
      expect(sitsOnCard, "the header row's backdrop is a card").toBe(true);
      expect(headerShades.self, "table header row vs its card").not.toBe(headerShades.behind);

      // The sign-in page renders with the cached palette too. `switch=1`
      // keeps the form (no dev auto-login, no going on into the app) and
      // leaves the stored token in place.
      await page.goto("/login?switch=1");
      // Level only: an event theme renames the wordmark (eltiemeso).
      const loginCard = page.getByRole("heading", { level: 1 }).locator("..");
      await expect(loginCard).toBeVisible();
      const loginShades = await backgroundAndBehind(loginCard);
      expect(loginShades.self, "login card vs page").not.toBe(loginShades.behind);
    });
  }
});

test.describe("Event themes", () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
    await resetAppearance(page);
    await page.goto("/settings");
    await expect(page.getByRole("heading", { name: /^appearance$/i })).toBeVisible();
    await page.getByRole("radio", { name: /^light$/i }).click();
  });

  test.afterEach(async ({ page }) => {
    await resetAppearance(page);
  });

  test("an event theme picked in Settings shows over the light palette, and the header's theme button turns it off", async ({ page }) => {
    const events = page.getByRole("group", { name: "Event themes" });
    const saved = page.waitForResponse(r => r.url().endsWith("/api/appearance") && r.request().method() === "PUT");
    await events.getByTestId("palette-halloween").click();
    const body = await (await saved).json();
    expect(body.data).toMatchObject({ event_palette: "halloween", light_palette: "paper", dark_palette: "dim" });

    // Halloween is dark: it is shown dark although the theme setting is light,
    // with its own wordmark.
    await expect(page.locator("html")).toHaveClass(/\bdark\b/);
    const rail = page.getByTestId("nav-rail-wordmark");
    await expect(rail).toHaveAccessibleName("OpenLoc");
    await expect(rail.locator('[aria-hidden="true"] svg').first()).toBeVisible();

    // The header button leaves the event theme instead of cycling the mode.
    const left = page.waitForResponse(r => r.url().endsWith("/api/appearance") && r.request().method() === "PUT");
    await page.getByRole("button", { name: "Turn off the Halloween theme" }).click();
    expect((await left).ok()).toBe(true);
    await expect(page.locator("html")).toHaveClass(/\blight\b/);
    await expect(page.getByRole("button", { name: "Theme: Light" })).toBeVisible();
    await expect(rail.locator('[aria-hidden="true"]')).toHaveCount(0);

    // Off on the server too: a reload stays on the light palette.
    await page.reload();
    await expect(page.locator("html")).toHaveClass(/\blight\b/);
    await expect(events.getByRole("button", { name: "Turn off" })).toHaveCount(0);
  });

  test("el Tiemeso's pieces keep their distance in a narrow header", async ({ page }) => {
    const saved = page.waitForResponse(r => r.url().endsWith("/api/appearance") && r.request().method() === "PUT");
    await page.getByRole("group", { name: "Event themes" }).getByTestId("palette-eltiemeso").click();
    expect((await saved).ok()).toBe(true);
    // The scattered pieces; the ristras at the ends have no inline position from the bottom.
    const pieces = page.getByTestId("header-icon-zone").locator('svg[style*="bottom"]');
    // Each set's lower limit is where its pieces collide first, so check every width.
    const zone = page.getByTestId("header-icon-zone");
    await expect(pieces.first()).toBeVisible();
    for (let width = 90; width <= 800; width += 10) {
      await zone.evaluate((el, w) => { el.style.flex = `0 0 ${w}px`; }, width);
      expect(await zone.evaluate(el => Math.round(el.getBoundingClientRect().width)), `zone at ${width}px`).toBe(width);
      const boxes = (await pieces.evaluateAll(els => els
        .map(el => el.getBoundingClientRect())
        .filter(r => r.width > 0)
        .map(r => ({ left: r.left, right: r.right })))).sort((a, b) => a.left - b.left);
      expect(boxes.length, `pieces shown in a ${width}px zone`).toBeGreaterThanOrEqual(width >= 140 ? 3 : width >= 100 ? 2 : 1);
      for (let k = 1; k < boxes.length; k++) {
        expect(boxes[k].left, `piece ${k} clear of the one before in a ${width}px zone`).toBeGreaterThanOrEqual(boxes[k - 1].right);
      }
    }
  });
});

test.describe("Picking a mode leaves an event theme", () => {
  test.afterEach(async ({ page }) => {
    await resetAppearance(page);
  });

  test("choosing Dark in Settings while Halloween is on turns Halloween off and shows the dark palette", async ({ page }) => {
    await login(page);
    await resetAppearance(page);
    await page.evaluate(() => localStorage.setItem("openloc-theme", "light"));
    await page.goto("/settings");
    const events = page.getByRole("group", { name: "Event themes" });
    const picked = page.waitForResponse(r => r.url().endsWith("/api/appearance") && r.request().method() === "PUT");
    await events.getByTestId("palette-halloween").click();
    expect((await picked).ok()).toBe(true);

    const left = page.waitForResponse(r => r.url().endsWith("/api/appearance") && r.request().method() === "PUT");
    const dark = page.getByRole("radio", { name: /^dark$/i });
    await dark.click();
    expect((await left).request().postDataJSON()).toMatchObject({ event_palette: "" });
    // The mode is saved inside a view transition, a frame after the click, and
    // the PUT can answer first. Checked means it is saved.
    await expect(dark).toBeChecked();

    await page.reload();
    await expect(page.locator("html")).toHaveClass(/\bdark\b/);
    await expect(events.getByTestId("palette-halloween")).toHaveAttribute("data-selected", "false");
    await expect(page.getByRole("group", { name: "Dark palette" }).getByTestId("palette-dim")).toHaveAttribute("data-selected", "true");
  });
});

test.describe("Event themes on their days", () => {
  test.afterEach(async ({ page }) => {
    await resetAppearance(page);
  });

  test("Halloween switches on by itself on Oct 30, and Turn off keeps it off for the rest of its days", async ({ page }) => {
    await login(page);
    const token = await page.evaluate(() => localStorage.getItem("token"));
    const res = await page.request.put("/api/appearance", {
      headers: { Authorization: `Bearer ${token}` },
      data: { ...CLEAN, event_auto: true },
    });
    expect(res.ok()).toBe(true);
    await page.evaluate(() => localStorage.setItem("openloc-theme", "light"));

    await page.clock.setFixedTime(new Date(2026, 9, 30, 12));
    await page.goto("/settings");
    const events = page.getByRole("group", { name: "Event themes" });
    await expect(events.getByTestId("palette-halloween")).toHaveAttribute("data-selected", "true");
    await expect(page.locator("html")).toHaveClass(/\bdark\b/);

    const saved = page.waitForResponse(r => r.url().endsWith("/api/appearance") && r.request().method() === "PUT");
    await events.getByRole("button", { name: "Turn off" }).click();
    expect((await saved).request().postDataJSON()).toMatchObject({ event_palette: "", event_auto_off: "halloween:2026" });

    // Still Oct 30 after a reload: it stays off.
    await page.reload();
    await expect(page.locator("html")).toHaveClass(/\blight\b/);
    await expect(events.getByTestId("palette-halloween")).toHaveAttribute("data-selected", "false");
  });

  test("the switch turns automatic event themes off", async ({ page }) => {
    await login(page);
    const token = await page.evaluate(() => localStorage.getItem("token"));
    await page.request.put("/api/appearance", { headers: { Authorization: `Bearer ${token}` }, data: { ...CLEAN, event_auto: true } });
    await page.evaluate(() => localStorage.setItem("openloc-theme", "light"));

    await page.clock.setFixedTime(new Date(2026, 11, 26, 12));
    await page.goto("/settings");
    await expect(page.locator("html")).toHaveClass(/\bdark\b/);

    const saved = page.waitForResponse(r => r.url().endsWith("/api/appearance") && r.request().method() === "PUT");
    await page.getByRole("switch", { name: "Turn event themes on automatically on their days" }).click();
    expect((await saved).request().postDataJSON()).toMatchObject({ event_auto: false });
    await expect(page.locator("html")).toHaveClass(/\blight\b/);
  });
});

// The favicon follows the app's theme, not the OS: the OS is dark here, so a
// light icon proves the app's choice won.
test.describe("Favicon follows the app theme", () => {
  const favicon = (page: Page) => page.locator('link[rel="icon"]');

  // A day with no event theme: a signed-out page has no saved appearance, so
  // on an event's days it would show that theme (and its mode).
  test.beforeEach(async ({ page }) => {
    await page.clock.setFixedTime(new Date(2026, 5, 15, 12));
  });

  test("signed in, switching the theme switches the favicon", async ({ page }) => {
    await page.emulateMedia({ colorScheme: "dark" });
    await login(page);
    await page.goto("/settings");
    await expect(page.getByRole("heading", { name: /^appearance$/i })).toBeVisible();

    await page.getByRole("radio", { name: /^light$/i }).click();
    await expect(favicon(page)).toHaveCount(1);
    await expect(favicon(page)).toHaveAttribute("href", /\/favicon\.svg$/);

    await page.getByRole("radio", { name: /^dark$/i }).click();
    await expect(favicon(page)).toHaveAttribute("href", /\/favicon-dark\.svg$/);
  });

  test("the login page uses the stored theme", async ({ page }) => {
    await page.emulateMedia({ colorScheme: "dark" });
    // `switch=1` keeps the form: no dev auto-login, no going on into the app.
    await page.goto("/login?switch=1");
    await page.evaluate(() => localStorage.setItem("openloc-theme", "light"));
    await page.reload();
    await expect(page.getByRole("heading", { name: "OpenLoc", level: 1 })).toBeVisible();
    await expect(favicon(page)).toHaveCount(1);
    await expect(favicon(page)).toHaveAttribute("href", /\/favicon\.svg$/);

    await page.evaluate(() => localStorage.setItem("openloc-theme", "dark"));
    await page.reload();
    await expect(favicon(page)).toHaveAttribute("href", /\/favicon-dark\.svg$/);
  });
});
