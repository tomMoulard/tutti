import type { Page } from "@playwright/test";
import { button, expect, type Hub, type Json, messages, test } from "./hub.ts";

const photo =
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";

const receive = (hub: Hub, name: string, file: Json) =>
  hub.call("Receive", { network: "instagram", fromAddress: name, fromName: name, files: [file] });

const open = (page: Page, name: string) => page.getByRole("button", { name: new RegExp(`^${name}`) }).click();

test("a picture for one time opens one time, and no device keeps it", async ({
  page,
  browser,
  hub,
}, info) => {
  const requests: string[] = [];
  page.on("request", (r) => {
    if (r.url().includes("/files/")) requests.push(`${r.method()} ${new URL(r.url()).pathname}`);
  });
  await receive(hub, "Ines", { name: "picture.jpg", mediaType: "image/png", data: photo, once: true });
  await open(page, "Ines");
  const card = button(page, "Open the photo one time");
  await expect(card).toHaveText("Photo. You can open it one time.");
  await page.screenshot({ path: info.outputPath("card.png") });
  // The chat shows no picture, and asks the hub for no file.
  await expect(button(page, "Open picture.jpg")).toHaveCount(0);
  expect(requests).toEqual([]);

  // A second device sees the same card.
  const second = await browser.newContext();
  await hub.logIn(second);
  const other = await second.newPage();
  await other.goto(hub.url);
  await open(other, "Ines");
  await expect(button(other, "Open the photo one time")).toBeVisible();

  // The first try fails, so the picture is still there.
  await page.route(
    "**/files/*/open",
    (r) => r.fulfill({ status: 502, body: "the network does not answer" }),
    {
      times: 1,
    },
  );
  await card.click();
  await expect(messages(page)).toContainText("the network does not answer");
  await expect(button(page, "Open Instagram")).toBeVisible();

  await card.click();
  const viewer = page.getByRole("dialog", { name: "Photo", exact: true });
  await expect(viewer.getByRole("img", { name: "Photo" })).toBeVisible();
  await expect(viewer).toContainText("Tutti keeps no copy. After you close it, it is gone.");
  await page.screenshot({ path: info.outputPath("viewer.png") });
  // The other device did not open it, and has nothing to open now.
  await expect(messages(other)).toContainText("Photo. Opened.");
  await expect(button(other, "Open the photo one time")).toHaveCount(0);
  await second.close();

  await viewer.getByRole("button", { name: "Close" }).click();
  await expect(viewer).toHaveCount(0);
  await expect(messages(page)).toContainText("Photo. Opened.");
  await expect(card).toHaveCount(0);
  await expect(button(page, "Open Instagram")).toHaveCount(0);
  expect(requests.filter((r) => !r.endsWith("/open"))).toEqual([]);
  // The copy of the device has a normal photo, so the check sees a kept file.
  // It does not have the photo for one time.
  const once = await fileId(hub, "Ines");
  await receive(hub, "Paul", { name: "normal.png", mediaType: "image/png", data: photo });
  await open(page, "Paul");
  await expect(button(page, "Open normal.png")).toBeVisible();
  const normal = await fileId(hub, "Paul");
  await expect.poll(() => keptFiles(page)).toContain(normal);
  expect(await keptFiles(page)).not.toContain(once);
  // After a new load, it is still open, and the hub gives nothing.
  await page.reload();
  await open(page, "Ines");
  await expect(messages(page)).toContainText("Photo. Opened.");
  const again = await page.request.post(`${hub.url}/files/${await fileId(hub, "Ines")}/open`);
  expect(again.status()).toBe(410);
});

/** The names of the files that the device keeps, in each database of the page. */
const keptFiles = (page: Page) =>
  page.evaluate(async () => {
    const keys: string[] = [];
    for (const { name } of await indexedDB.databases()) {
      const db = await new Promise<IDBDatabase>((done, fail) => {
        const r = indexedDB.open(name ?? "");
        r.onsuccess = () => done(r.result);
        r.onerror = () => fail(r.error);
      });
      if (db.objectStoreNames.contains("files")) {
        const all = await new Promise<IDBValidKey[]>((done, fail) => {
          const r = db.transaction("files").objectStore("files").getAllKeys();
          r.onsuccess = () => done(r.result);
          r.onerror = () => fail(r.error);
        });
        keys.push(...all.map(String));
      }
      db.close();
    }
    return keys;
  });

async function fileId(hub: Hub, name: string): Promise<string> {
  const chat = await hub.call("GetPersonChat", { personId: await personOf(hub, name) });
  return chat.messages.at(-1).attachments[0].id;
}

test("a video for one time that Instagram does not give opens on Instagram", async ({ page, hub }) => {
  await receive(hub, "Noor", { name: "video.mp4", mediaType: "video/mp4", once: true });
  await open(page, "Noor");
  await expect(messages(page)).toContainText("Video. You can open it one time, only on Instagram.");
  await expect(button(page, "Open the video one time")).toHaveCount(0);
  // The test sends nothing to the real Instagram: this page takes its place.
  const asked: string[] = [];
  await page.context().route(/^https:\/\/([^/]+\.)?instagram\.com\//, (r) => {
    asked.push(r.request().url());
    return r.fulfill({ contentType: "text/html", body: "<title>The simulated Instagram</title>" });
  });
  const tab = page.waitForEvent("popup");
  await button(page, "Open Instagram").click();
  await expect(await tab).toHaveTitle("The simulated Instagram");
  expect(asked).toEqual(["https://www.instagram.com/direct/inbox/"]);
});

test("a video for one time plays on the complete screen", async ({ page, hub }) => {
  await receive(hub, "Vera", { name: "video.mp4", mediaType: "video/mp4", data: photo, once: true });
  await open(page, "Vera");
  await button(page, "Open the video one time").click();
  const viewer = page.getByRole("dialog", { name: "Video", exact: true });
  await expect(viewer.locator("video")).toBeAttached();
  await viewer.getByRole("button", { name: "Close" }).click();
  await expect(messages(page)).toContainText("Video. Opened.");
  expect(
    (await hub.call("GetPersonChat", { personId: await personOf(hub, "Vera") })).messages.at(-1)
      .attachments[0],
  ).toMatchObject({ once: true, opened: true });
});

async function personOf(hub: Hub, name: string): Promise<string> {
  const { chats } = await hub.call("ListChats");
  return chats.find((c: Json) => c.title === name).personId;
}
