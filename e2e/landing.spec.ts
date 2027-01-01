import { readFile } from "node:fs/promises";
import { devices, expect, type Locator, type Page, test } from "@playwright/test";

// The page at tutti.SITE, which needs no hub. The files come from
// deploy/landing, and each other address fails the test.
const hosting = "https://tutti.cyprin.eu";
const ownServer = "https://tutti.example.com";
const root = new URL("..", import.meta.url);
const types: Record<string, string> = { html: "text/html", woff2: "font/woff2" };

async function openPage(page: Page, site = hosting) {
  const outside: string[] = [];
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname === "/" ? "/index.html" : url.pathname;
    const type = types[path.split(".").pop() ?? ""];
    if (url.origin !== site) outside.push(url.href);
    if (url.origin === site && type)
      return route.fulfill({ path: new URL(`deploy/landing${path}`, root).pathname, contentType: type });
    return route.fulfill({ contentType: "text/html", body: `The address ${url.href}` });
  });
  await page.goto(site);
  return outside;
}

const agents = {
  mac: devices["Desktop Safari"].userAgent,
  windows: devices["Desktop Chrome"].userAgent.replace(/\(.*?\)/, "(Windows NT 10.0; Win64; x64)"),
  android: devices["Pixel 7"].userAgent,
  iphone: devices["iPhone 15"].userAgent,
};
const open = (page: Page) => page.getByRole("main").getByRole("link", { name: "Open Tutti", exact: true });
const card = (page: Page, name: string) =>
  page.getByRole("article").filter({ has: page.getByRole("heading", { name, exact: true }) });

const rgb = (hex: string) =>
  `rgb(${[1, 3, 5].map((i) => Number.parseInt(hex.slice(i, i + 2), 16)).join(", ")})`;

test("the page asks no other site, and has its own font", async ({ page }) => {
  const outside = await openPage(page);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("One chat for each person.");
  await page.evaluate(() => document.fonts.ready);
  expect(await page.evaluate(() => [...document.fonts].map((f) => f.status))).toEqual([
    "loaded",
    "loaded",
    "loaded",
  ]);
  expect(outside).toEqual([]);
});

test("the page names the networks that Tutti has", async ({ page }) => {
  await openPage(page);
  const code = await readFile(new URL("internal/core/network.go", root), "utf8");
  const names = [...code.matchAll(/\{ID: "\w+", Label: "([^"]+)"/g)].map((m) => m[1] ?? "");
  const region = page.getByRole("region", { name: "networks, one list" });
  const shown = await region.getByRole("listitem").allTextContents();
  expect(shown.toSorted()).toEqual(names.toSorted());
  const words = [
    "Ten",
    "Eleven",
    "Twelve",
    "Thirteen",
    "Fourteen",
    "Fifteen",
    "Sixteen",
    "Seventeen",
    "Eighteen",
  ];
  await expect(region.getByRole("heading")).toHaveText(`${words[names.length - 10]} networks, one list`);
});

test("a network has the color of the app, and a yellow line marks the next one", async ({ page }) => {
  await openPage(page);
  const theme = await readFile(new URL("apps/client/src/theme.ts", root), "utf8");
  const colors = [...theme.matchAll(/^ {2}(\w+): \["(#\w{6})", "(#\w{6})"\],$/gm)];
  expect(colors.length).toBeGreaterThan(10);
  const region = page.getByRole("region", { name: "networks, one list" });
  for (const [column, colorScheme] of [
    [2, "light"],
    [3, "dark"],
  ] as const) {
    await page.emulateMedia({ colorScheme });
    for (const color of colors)
      await expect(region.locator(`.net.${color[1]}`)).toHaveCSS(
        "background-color",
        rgb(color[column] ?? ""),
      );
  }
  const next = page.locator("#composer .net.next");
  await expect(next).toHaveCSS("box-shadow", "rgb(255, 221, 51) 0px 0px 0px 3px");
  await next.click();
  await expect(next).toHaveClass("net next sms");
});

test("the page has the spaces of the mockup", async ({ page }) => {
  await page.setViewportSize({ width: 1360, height: 900 });
  await openPage(page);
  const box = async (what: Locator) => (await what.boundingBox()) ?? { x: 0, y: 0, width: 0, height: 0 };
  const main = page.getByRole("main");
  const width = async (text: string) => Math.round((await box(main.getByText(text, { exact: true }))).width);
  expect(await width("Retry")).toBe(68);
  expect(await width("Merge")).toBe(75);
  expect(await width("Not the same person")).toBe(176);
  expect(await width("Everyone")).toBe(95);
  await expect(main.getByText("Northlight", { exact: true })).toHaveCSS("font-size", "13px");
  const who = page.getByRole("region", { name: "Who can read what" });
  const text = await box(who.getByText(/^A server that shows/));
  expect((await box(who.getByRole("table"))).y - text.y - text.height).toBeCloseTo(36, 0);

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByRole("listitem").filter({ hasText: "WhatsApp" })).toHaveCSS("font-size", "15px");
  const title = await box(page.getByRole("heading", { level: 1 }));
  expect(title.y).toBeCloseTo(100, 0);
  const note = await box(page.locator("#idle"));
  const example = await box(page.getByRole("region", { name: "An example of a chat" }));
  expect(example.y - note.y - note.height).toBeCloseTo(36, 0);
});

test("the page tells when Tutti merges two people by itself", async ({ page }) => {
  await openPage(page);
  await expect(card(page, "Merge two people on a guess")).toContainText(
    "It suggests. Only one contact of your address book becomes one chat by itself, and you can split it again.",
  );
});

test("the example changes its network and shows the message", async ({ page }) => {
  await openPage(page);
  const example = page.getByRole("region", { name: "An example of a chat" });
  const field = example.getByLabel("Message to Inès");
  const mine = example.getByRole("log").getByText("I will send it at 17:30.");
  await expect(example.getByText("WhatsApp, +33 6 55 50 41 18")).toBeVisible();
  await example.getByRole("button", { name: "Goes by WhatsApp. Change the network" }).click();
  await expect(example.getByText("SMS, +33 6 55 50 41 18")).toBeVisible();
  await example.getByRole("button", { name: "Send by SMS" }).click();
  await expect(mine).toBeVisible();
  await expect(field).toHaveValue("");
  await expect(example.getByText("Sending")).toBeVisible();
  await expect(example.getByText("Sent by SMS")).toBeVisible();
  await expect(example.getByText("Sending")).toBeHidden();

  // An empty field sends nothing. The text of the user stays a text.
  await field.press("Enter");
  await example.getByRole("button", { name: "Goes by SMS. Change the network" }).click();
  await field.fill("<b>Hello</b>");
  await field.press("Enter");
  await expect(example.getByRole("log").getByText("<b>Hello</b>")).toBeVisible();
  await expect(example.getByText("Sent by email")).toBeVisible();
  await expect(example.getByText(/^Sent by/)).toHaveCount(2);
  await example.getByRole("button", { name: "Goes by Email. Change the network" }).click();
  await expect(example.getByRole("button", { name: "Send by WhatsApp" })).toBeVisible();
});

test("the commands for an own server can be copied", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await openPage(page);
  const start = page.getByRole("region", { name: "Run it at home, or start on ours" });
  const copied = () => page.evaluate(() => navigator.clipboard.readText());
  await start.getByRole("button", { name: "Copy" }).click();
  await expect(start.getByRole("button", { name: "Copied" })).toBeVisible();
  expect(await copied()).toBe(
    [
      "mkdir -p ~/tutti-home && cd ~/tutti-home",
      "curl -fsSLO https://github.com/\\",
      "tomMoulard/tutti/releases/latest/\\",
      "download/compose.yaml",
      "docker compose up -d",
    ].join("\n"),
  );
  await expect(start.getByText("localhost:8080", { exact: true })).toBeVisible();

  await start.getByRole("button", { name: "With a domain, updates itself" }).click();
  await expect(start.getByText("localhost:8080", { exact: true })).toBeHidden();
  await start.getByRole("button", { name: "Copy" }).click();
  expect(await copied()).toMatch(
    /^mkdir -p ~\/tutti-server && cd ~\/tutti-server\ncurl .*\n\.\/setup\.sh example\.com traefik\n\.\/update\.sh\n/,
  );
  await expect(start.getByText("the Docker network of your Traefik")).toBeVisible();
  await expect(start.getByText("grep GATE_PASSWORD .env")).toBeVisible();
});

for (const [device, offer, name] of [
  ["mac", "Get the Mac app", "Mac"],
  ["android", "Get the Android app", "Android"],
  ["iphone", "Add it to your iPhone", "iPhone"],
  ["windows", "See the apps", "Browser"],
] as const)
  test.describe(`on ${device}`, () => {
    test.use({ userAgent: agents[device] });

    test("the page offers the app of this device", async ({ page }) => {
      await openPage(page);
      await expect(page.getByRole("link", { name: offer })).toHaveAttribute("href", "#apps");
      await expect(page.getByText("This device").filter({ visible: true })).toHaveCount(1);
      await expect(card(page, name).getByText("This device")).toBeVisible();
    });

    test("the button opens the app, or the browser", async ({ page }) => {
      await openPage(page);
      const frames: string[] = [];
      await page.exposeFunction("tell", (src: string) => frames.push(src));
      await page.evaluate(() => {
        const tell = (window as unknown as { tell: (src: string) => void }).tell;
        new MutationObserver((changes) => {
          for (const node of changes.flatMap((c) => [...c.addedNodes]))
            if (node instanceof HTMLIFrameElement) tell(node.src);
        }).observe(document.body, { childList: true });
      });
      await open(page).click();
      if (device === "mac" || device === "android") {
        await expect(page.getByText("Opening the Tutti app")).toBeVisible();
        await page.getByRole("link", { name: "Open in the browser" }).click();
        expect(frames).toEqual(["tutti://open"]);
      }
      await expect(page.getByText(`The address ${hosting}/app`)).toBeVisible();
    });
  });

for (const device of ["mac", "android", "iphone"] as const)
  test.describe(`on ${device}, with an own server`, () => {
    test.use({ userAgent: agents[device] });

    test("the page offers no app that opens a different server", async ({ page }) => {
      await openPage(page, ownServer);
      await expect(page.getByText("so this server does not offer them")).toBeVisible();
      await expect(page.getByText("The files come straight from this Tutti server")).toBeHidden();
      for (const name of ["Android", "Mac"]) await expect(card(page, name)).toBeHidden();
      await expect(
        card(page, device === "iphone" ? "iPhone" : "Browser").getByText("This device"),
      ).toBeVisible();
      await open(page).click();
      await expect(page.getByText(`The address ${ownServer}/app`)).toBeVisible();
    });
  });

test("the hosting is the server that the apps open, also on the page of an own server", async ({ page }) => {
  await openPage(page, ownServer);
  const link = page.getByRole("link", { name: "Use our hosting" });
  const address = (await link.getAttribute("href"))?.replace(/\/$/, "");
  for (const app of ["android", "mac"])
    expect(await readFile(new URL(`scripts/build-${app}.sh`, root), "utf8")).toContain(
      `{SERVER:-${address}}`,
    );
  await link.click();
  await expect(page.getByText(`The address ${hosting.replace("tutti", "app.tutti")}/`)).toBeVisible();
});

test("the apps come from the server of the page, and their cards have the space of the mockup", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1360, height: 960 });
  await openPage(page);
  const apps = page.getByRole("region", { name: "Get the app" });
  await expect(apps.locator(".text").filter({ visible: true })).toHaveText(
    "The files come straight from this Tutti server, so they always fit its version.",
  );
  await expect(card(page, "Android")).toContainText("tutti.apk. Can also carry your SMS");
  await expect(card(page, "Android").locator(".small")).toHaveCSS("line-height", "21px");
  await expect(apps.locator(".stack")).toHaveCSS("row-gap", "12px");
  await expect(page.getByRole("link", { name: "Read the source" })).toHaveCSS("font-weight", "400");
});

test("the picture of the server has large icons", async ({ page }) => {
  await openPage(page);
  const picture = page.locator(".drawing");
  await expect(picture.locator(".box .icon").first()).toHaveCSS("width", "24px");
  for (const icon of await picture.locator(".devices .icon").all())
    await expect(icon).toHaveCSS("width", "22px");
});

test("a download tells the next step", async ({ page }) => {
  await openPage(page);
  // The page stays, as with a real file.
  await page.evaluate(() => addEventListener("click", (e) => e.preventDefault()));
  await expect(card(page, "Android").getByRole("link")).toHaveAttribute("href", "/tutti.apk");
  await card(page, "Android").getByRole("link").click();
  await expect(page.getByText("Android asks you to allow apps from this source.")).toBeVisible();
  await expect(card(page, "Mac").getByRole("link")).toHaveAttribute("href", "/mac/Tutti.zip");
  await card(page, "Mac").getByRole("link").click();
  await expect(page.getByText("then move Tutti to Applications")).toBeVisible();
  await expect(card(page, "iPhone")).toContainText('Touch the Share button, then "Add to Home Screen".');
});

for (const width of [320, 390, 768, 1000, 1360])
  test(`the page fits a screen of ${width} points`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await openPage(page);
    const wide = await page.evaluate(() =>
      [...document.querySelectorAll("main *, header *, footer *")]
        .filter((e) => !e.closest("[aria-hidden] svg") && e.getBoundingClientRect().right > innerWidth + 1)
        .map((e) => e.outerHTML.slice(0, 80)),
    );
    expect(wide).toEqual([]);
    const cut = await page
      .locator("pre")
      .evaluateAll((all) => all.some((e) => e.scrollWidth > e.clientWidth));
    expect(cut).toBe(false);
    // Who can read what is complete on each screen.
    await expect(page.getByText("The people who run Tutti could read them")).toBeVisible();
  });
