import { test, expect } from "@playwright/test";
import { login } from "./helpers";

test.describe("Multi-file Upload", () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test("upload button says 'Upload files' and input accepts multiple", async ({
    page,
  }) => {
    await page.getByRole("link", { name: /demo project/i }).click();
    await page.getByRole("link", { name: /^files$/i }).click();

    const uploadBtn = page.getByRole("button", { name: /upload files/i });
    await expect(uploadBtn).toBeVisible();

    // Verify the hidden file input has the `multiple` attribute
    const fileInput = page.locator('input[type="file"]');
    await expect(fileInput).toHaveAttribute("multiple", "");
  });

  // The popup stays mounted through its close animation, so every title it
  // renders on the way out is on screen for a frame. Record them all until it
  // unmounts: anything other than the title it opened with is a visible flick.
  test("cancelling the upload dialog keeps its content until it is gone", async ({ page }) => {
    await page.getByRole("link", { name: /demo project/i }).click();
    await page.getByRole("link", { name: /^files$/i }).click();

    await page.locator('input[type="file"]').setInputFiles({
      name: "upload-cancel.txt",
      mimeType: "text/plain",
      buffer: Buffer.from("cancel check"),
    });
    const dialog = page.locator('[data-slot="alert-dialog-content"]');
    await expect(dialog).toContainText(/upload 1 file/i);

    const titles = page.evaluate(
      () =>
        new Promise<string[]>(resolve => {
          const seen = new Set<string>();
          const record = () => {
            const title = document.querySelector('[data-slot="alert-dialog-title"]');
            if (!title) {
              observer.disconnect();
              resolve([...seen]);
              return;
            }
            seen.add(title.textContent ?? "");
          };
          const observer = new MutationObserver(record);
          observer.observe(document.body, { subtree: true, childList: true, characterData: true });
          record();
        }),
    );
    await page.getByRole("button", { name: /^cancel$/i }).click();

    expect(await titles).toEqual(["Upload 1 file"]);
    await expect(dialog).toHaveCount(0);
  });

  test("drag overlay text says 'Drop files to upload'", async ({ page }) => {
    await page.getByRole("link", { name: /demo project/i }).click();
    await page.getByRole("link", { name: /^files$/i }).click();

    // Simulate dragenter via evaluate to trigger React's synthetic event. The
    // drop zone guards on `dataTransfer.types.includes('Files')` (isFileDrag)
    // so non-file drags don't flash the overlay — add a File so `types` includes
    // 'Files' and the overlay shows.
    const dropZone = page.locator('[data-slot="page-container"].relative');
    await dropZone.evaluate((el) => {
      const dt = new DataTransfer();
      dt.items.add(new File(["x"], "x.txt", { type: "text/plain" }));
      const event = new DragEvent("dragenter", { bubbles: true, dataTransfer: dt });
      el.dispatchEvent(event);
    });

    await expect(page.getByText("Drop files to upload")).toBeVisible();
  });
});
