import assert from "node:assert/strict";
import test from "node:test";
import { isOwnOrigin, siteAddress } from "./siteTabs.ts";

test("an address is read as a site, a file path is not", () => {
  assert.equal(siteAddress("localhost:5173"), "http://localhost:5173/");
  assert.equal(siteAddress("127.0.0.1:3000/a?b=1"), "http://127.0.0.1:3000/a?b=1");
  assert.equal(siteAddress("example.com/docs"), "https://example.com/docs");
  assert.equal(siteAddress("http://intranet/wiki"), "http://intranet/wiki");
  for (const path of ["README.md", "src/App.tsx", "main.go", "install.sh", "docs", "", "two words.com"]) assert.equal(siteAddress(path), "", path);
});

test("only plain web addresses are accepted", () => {
  for (const bad of ["javascript:alert(1)", "file:///C:/secret.txt", "data:text/html,hi", "https://name:secret@example.com/"]) assert.equal(siteAddress(bad), "", bad);
});

test("the app and its server are recognised under any loopback name", () => {
  const own = ["http://127.0.0.1:8090", "http://wails.localhost"];
  assert.equal(isOwnOrigin("http://localhost:8090/x", own), true);
  assert.equal(isOwnOrigin("http://localhost:5173/", own), false);
  assert.equal(isOwnOrigin("https://example.com/", own), false);
});
