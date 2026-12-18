// APPSTORE-C-24 and APPSTORE-C-86 from the window side: after the source is
// removed the window reads an empty catalogue and shows the distinct empty
// states for discovery and program management, with no empty action control
// (APPSTORE-AC-4, APPSTORE-C-24, APPSTORE-C-31, APPSTORE-C-86).

import assert from "node:assert/strict";
import test from "node:test";

import { createAppCenter } from "../../assets/app.js";
import {
  appCenterPage,
  elementsOf,
  fakeDocument,
  fakeElement,
  fakeFetch,
  fakeIntervals,
  fakeWindow,
  settle,
} from "./harness.js";

const consoleOrigin = "https://console.example.test";
const pagePath = consoleOrigin + "/api/v1/pages/app-center";

function address() {
  return (
    "https://app-center.kos.tsic.top/app-assets/kos-appstore/app-center/1.0.0/sha256:abc/assets/index.html" +
    "?kos-console=" + encodeURIComponent(consoleOrigin) + "&kos-window=w-1"
  );
}

test("来源移除__窗口不残留条目且发现与程序管理给出不同空态", async () => {
  const mounts = {
    status: fakeElement("p"),
    entries: fakeElement("ul"),
    "entries-empty": fakeElement("p"),
    "entries-no-match": fakeElement("p"),
    installed: fakeElement("ul"),
    "installed-empty": fakeElement("p"),
    detail: fakeElement("div"),
    application: fakeElement("div"),
  };
  const document = fakeDocument(mounts);
  const window = fakeWindow(address());
  const network = fakeFetch({
    ["GET " + pagePath]: { status: 200, body: appCenterPage([], undefined, [], [], []) },
  });
  createAppCenter({
    document,
    window,
    fetch: network.fetch,
    setInterval: fakeIntervals().setInterval,
  }).start();
  window.deliver({
    origin: consoleOrigin,
    source: window.parent,
    data: { type: "init", token: "window-token", theme: "system", capabilities: [], expiresAt: "2026-12-15T15:00:00Z" },
  });
  await settle();

  assert.equal(document.getElementById("entries").children.length, 0);
  assert.equal(document.getElementById("entries-empty").hidden, false);
  assert.equal(document.getElementById("entries-empty").textContent, "暂无可见目录条目");
  assert.equal(document.getElementById("installed").children.length, 0);
  assert.equal(document.getElementById("installed-empty").hidden, false);
  assert.equal(document.getElementById("installed-empty").textContent, "暂无已安装程序");
  assert.notEqual(
    document.getElementById("entries-empty").textContent,
    document.getElementById("installed-empty").textContent,
    "the discovery and program-management empty states stay distinct",
  );
  assert.match(document.getElementById("status").textContent, /0 个条目 · 0 个已安装应用/);
  assert.match(document.getElementById("detail").textContent, /选择一个条目/);
  assert.match(document.getElementById("application").textContent, /选择一个已安装程序/);

  // No entry survives the removal and neither empty state carries an action.
  assert.doesNotMatch(document.getElementById("detail").textContent, /Redis|sha256:/);
  assert.deepEqual(elementsOf(mounts.detail, "button"), []);
  assert.deepEqual(elementsOf(mounts.application, "button"), []);
  assert.deepEqual(elementsOf(mounts.installed, "button"), []);
  assert.deepEqual(elementsOf(mounts.entries, "button"), []);
  assert.deepEqual(network.calls.map((call) => call.method + " " + call.url), ["GET " + pagePath]);
});
