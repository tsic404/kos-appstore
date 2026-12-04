// APPSTORE-TC-169 from the window side: the app center is where the installed
// application's target version, update notice and upgrade entry appear. The
// window offers no platform or extension upgrade entry and no separate check
// for updates, so the only upgrade the operator sees here is the application's
// own (APPSTORE-AC-77, APPSTORE-C-79, APPSTORE-C-80, UPDATER-C-1).

import assert from "node:assert/strict";
import test from "node:test";

import { createAppCenter } from "../../../assets/app.js";
import {
  appCenterPage,
  buttonWith,
  fakeDocument,
  fakeElement,
  fakeFetch,
  fakeIntervals,
  fakeWindow,
  elementsOf,
  elementsWithClass,
  rowValue,
  settle,
} from "../../shell/harness.js";

const consoleOrigin = "https://console.example.test";
const pagePath = consoleOrigin + "/api/v1/pages/app-center";

function address() {
  return (
    "https://app-center.kos.tsic.top/app-assets/kos-appstore/app-center/1.0.0/sha256:abc/assets/index.html" +
    "?kos-console=" + encodeURIComponent(consoleOrigin) + "&kos-window=w-1"
  );
}

// web is the offered higher version of the installed application.
const web = {
  source: "kos-appstore",
  id: "web",
  name: "Web",
  version: "2.0.0",
  digest: "sha256:2222",
  definition: "web",
  installable: true,
  dependencies: [],
  permissions: [],
  config: [],
};

// site is the installed application the catalogue offers 2.0.0 for.
const site = {
  namespace: "default",
  name: "site",
  definition: "web",
  phase: "Ready",
  health: "Healthy",
  conditions: [{ type: "Reconciled", status: "True" }],
  update: {
    available: true,
    version: "2.0.0",
    digest: "sha256:2222",
    installedDigest: "sha256:1111",
  },
};

async function open() {
  const document = fakeDocument({
    status: fakeElement("p"),
    entries: fakeElement("ul"),
    "entries-empty": fakeElement("p"),
    installed: fakeElement("ul"),
    "installed-empty": fakeElement("p"),
    detail: fakeElement("div"),
    application: fakeElement("div"),
    install: fakeElement("div"),
  });
  const window = fakeWindow(address());
  const network = fakeFetch({
    ["GET " + pagePath]: { status: 200, body: appCenterPage([web], undefined, [site]) },
  });
  createAppCenter({ document, window, fetch: network.fetch, setInterval: fakeIntervals().setInterval }).start();
  window.deliver({
    origin: consoleOrigin,
    source: window.parent,
    data: { type: "init", token: "window-token", theme: "dark", capabilities: [], expiresAt: "2026-11-13T15:00:00Z" },
  });
  await settle();
  return { document, network };
}

test("应用中心给出目标版本与唯一升级入口，窗口不提供平台或扩展升级入口", async () => {
  const { document } = await open();

  // The notice, its target version and the upgrade entry appear with the page
  // read, with no check action (APPSTORE-C-80).
  const installed = document.getElementById("installed");
  assert.match(installed.textContent, /更新可用：2\.0\.0/);
  assert.equal(elementsWithClass(installed, "update-available").length, 1);

  installed.children[0].children[0].click();
  const panel = document.getElementById("application");
  assert.match(panel.textContent, /当前步骤：升级预览/);
  assert.equal(rowValue(panel, "目标版本"), "2.0.0");

  const upgrades = elementsOf(panel, "button").filter((button) => button.textContent.includes("升级"));
  assert.equal(upgrades.length, 1, "the app center must offer exactly one upgrade entry");
  assert.match(upgrades[0].textContent, /升级到 2\.0\.0/);

  // The platform and extension upgrade surfaces belong to the update page, not
  // this window: no preflight, platform or extension entry appears here
  // (UPDATER-C-1).
  for (const root of [installed, panel, document.getElementById("install")]) {
    for (const label of ["预检", "平台升级", "扩展升级", "检查更新", "组件升级"]) {
      assert.equal(buttonWith(root, label), null, "the window must not offer " + label);
    }
  }
  assert.doesNotMatch(document.getElementById("status").textContent, /平台|扩展/);
});
