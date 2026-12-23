// Writes the app icon of the macOS bundle and the Windows exe from desktop/frontend/public/icons/icon.svg.
// Run it by hand after the SVG changed, and commit the two files:
//   cd desktop/frontend && node ../../packaging/icons/build.mjs
// It needs the frontend's npm packages with Playwright's Chromium, and Go.
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";

const root = resolve(import.meta.dirname, "../..");
const { chromium } = createRequire(join(root, "desktop/frontend/package.json"))("@playwright/test");
const svg = readFileSync(join(root, "desktop/frontend/public/icons/icon.svg"), "utf8");
const browser = await chromium.launch();

/** `share`: how much of the canvas the drawing takes. macOS icons leave a margin (824 of 1024). */
async function png(size, share) {
  const page = await browser.newPage({ viewport: { width: size, height: size } });
  const side = size * share;
  await page.setContent(`<style>*{margin:0}body{display:grid;place-items:center;height:100vh}svg{display:block;width:${side}px;height:${side}px}</style>${svg}`);
  const image = await page.screenshot({ omitBackground: true });
  await page.close();
  return image;
}

const chunks = [];
for (const [type, size] of [["icp4", 16], ["icp5", 32], ["ic07", 128], ["ic08", 256], ["ic09", 512], ["ic10", 1024], ["ic11", 32], ["ic12", 64], ["ic13", 256], ["ic14", 512]]) {
  const image = await png(size, 824 / 1024);
  const head = Buffer.alloc(8);
  head.write(type, 0, "ascii");
  head.writeUInt32BE(image.length + 8, 4);
  chunks.push(head, image);
}
const body = Buffer.concat(chunks);
const head = Buffer.alloc(8);
head.write("icns", 0, "ascii");
head.writeUInt32BE(body.length + 8, 4);
writeFileSync(join(root, "packaging/macos/AppIcon.icns"), Buffer.concat([head, body]));

const work = mkdtempSync(join(tmpdir(), "createcode-icon-"));
const names = [];
for (const size of [16, 24, 32, 48, 64, 256]) {
  names.push(`icon-${size}.png`);
  writeFileSync(join(work, `icon-${size}.png`), await png(size, 1));
}
await browser.close();
// Wails takes the window and taskbar icon from the resource with the id 3.
writeFileSync(join(work, "winres.json"), JSON.stringify({ RT_GROUP_ICON: { "#3": { "0000": names } } }));
execFileSync("go", ["run", "github.com/tc-hib/go-winres@v0.3.3", "make", "--in", join(work, "winres.json"), "--arch", "amd64", "--out", join(root, "desktop/icon")], { stdio: "inherit" });
