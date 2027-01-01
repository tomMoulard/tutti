import type { Page } from "@playwright/test";
import { button, expect, openSettings, test } from "./hub.ts";

test.use({ withOllama: true });

const sheet = (page: Page) => page.getByRole("dialog", { name: "Choose the model" });
const next = (page: Page) =>
  page.getByRole("dialog", { name: "Connect a local model" }).getByRole("button", { name: "Next" });
const choice = (page: Page, name: string) => sheet(page).getByRole("button", { name, exact: true });

test("a local model tells its size, downloads, stops, and is then a model of the user", async ({
  page,
  hub,
  ollama,
}) => {
  await openSettings(page, "Assistant");
  await expect(page.getByText("On your own computer or server", { exact: true })).toBeVisible();
  await button(page, "Local model: Set up").click();
  await next(page).click();
  await expect(choice(page, "Llama 3.2 3B")).toHaveAttribute("aria-pressed", "true");
  await expect(choice(page, "Llama 3.2 3B")).toContainText("Meta, 2.0 GB");
  await expect(choice(page, "gpt-oss 20B")).toContainText("OpenAI, 14 GB");
  await expect(sheet(page)).toContainText("The disk has 50 GB free.");

  const search = sheet(page).getByLabel("Search models");
  await search.fill("nothing");
  await expect(sheet(page).getByRole("status")).toHaveText("No model looks like “nothing”.");
  await search.fill("alibaba");
  await choice(page, "Qwen3 8B").click();
  await choice(page, "Download Qwen3 8B").click();
  await expect(sheet(page)).toHaveCount(0);
  await expect(page.getByText("Qwen3 8B, downloading, 0%")).toBeVisible();
  await button(page, "Local model: Stop the download").click();
  await expect(page.getByText("On your own computer or server", { exact: true })).toBeVisible();
  await expect.poll(() => ollama?.stopped()).toBe(true);

  await button(page, "Local model: Set up").click();
  await next(page).click();
  await choice(page, "Download Llama 3.2 3B").click();
  await expect(button(page, "Local model: Change")).toBeVisible();
  await ollama?.say({ status: "pulling a", digest: "a", total: 2e9, completed: 5e8 });
  await expect(page.getByText("Llama 3.2 3B, downloading, 25%")).toBeVisible();
  await ollama?.say({ status: "success" });
  await expect(page.getByText(/^Llama 3\.2 3B, at 127\.0\.0\.1/)).toBeVisible();
  await expect(page.getByText("In use")).toBeVisible();

  // The computer has this model already, so it needs no download.
  await button(page, "Local model: Change").click();
  await expect(choice(page, "Phi-4 mini")).toContainText("Microsoft, 2.5 GB, on your computer");
  await expect(choice(page, "my-own-model")).toContainText("On your computer");
  await choice(page, "Phi-4 mini").click();
  await choice(page, "Use Phi-4 mini").click();
  await expect(page.getByRole("group", { name: "Local model" })).toContainText(
    /Phi-4 mini, at .*In use|In use.*Phi-4 mini, at /,
  );
  const { models } = await hub.call("ListModels");
  expect(models.map((m: { model: string; inUse?: boolean }) => [m.model, m.inUse ?? false])).toEqual([
    ["llama3.2:3b", false],
    ["phi4-mini:3.8b", true],
  ]);
});

test("the sheet tells why a local model cannot download", async ({ page, ollama }) => {
  if (!ollama) throw new Error("no simulated Ollama");
  ollama.state.off = true;
  await openSettings(page, "Assistant");
  await button(page, "Local model: Set up").click();
  await next(page).click();
  const connect = page.getByRole("dialog", { name: "Connect a local model" });
  await expect(connect.getByRole("alert")).toContainText("This address does not answer.");
  await page.context().route("https://ollama.com/**", (r) => r.fulfill({ body: "The page of Ollama" }));
  const opened = page.waitForEvent("popup");
  await connect.getByRole("button", { name: "Get Ollama" }).click();
  await (await opened).close();
  ollama.state.off = false;
  await next(page).click();
  await expect(choice(page, "Download Llama 3.2 3B")).toBeEnabled();

  await choice(page, "Download Llama 3.2 3B").click();
  await expect(page.getByText(/^Llama 3\.2 3B, downloading/)).toBeVisible();
  await ollama.say({ error: "no connection" });
  await expect(page.getByText("Llama 3.2 3B: no connection")).toBeVisible();

  // The disk has no space for the other files of the largest model.
  await page.route("**/ListLocalModels", async (r) => {
    const answer = await r.fetch();
    const body = await answer.json();
    body.freeBytes = "5000000000";
    body.models[6].missingBytes = "4000000000";
    body.models[6].fits = false;
    await r.fulfill({ response: answer, json: body });
  });
  await page.reload();
  await openSettings(page, "Assistant");
  await button(page, "Local model: Set up").click();
  await next(page).click();
  await expect(sheet(page).getByRole("alert")).toHaveText("no connection");
  await choice(page, "gpt-oss 20B").click();
  await expect(sheet(page)).toContainText(
    "The disk has 5.0 GB free. gpt-oss 20B needs 4.0 GB, and 2.0 GB must stay free.",
  );
  await expect(choice(page, "Download gpt-oss 20B")).toBeDisabled();
  await choice(page, "Cancel").click();
  await expect(sheet(page)).toHaveCount(0);
});
