// APPSTORE-TC-172 from the window side: the executable upgrade shows its target,
// submits, and reports the result from the next page read; the application whose
// sensitive parameter is set is refused with the field named, no write, no value
// and no confirmation or bypass. A read-only account's refused write is covered
// by the control-plane half of the case (APPSTORE-AC-81, APPSTORE-C-79,
// APPSTORE-C-81, APPSTORE-TC-172).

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
const openAddress = consoleOrigin + "/api/v1/resources/Application/open-app?namespace=default";
const guardAddress = consoleOrigin + "/api/v1/resources/Application/guard-app?namespace=default";

function address() {
  return (
    "https://app-center.kos.tsic.top/app-assets/kos-appstore/app-center/1.0.0/sha256:abc/assets/index.html" +
    "?kos-console=" + encodeURIComponent(consoleOrigin) + "&kos-window=w-1"
  );
}

const openEntry = {
  source: "acceptance-catalogue",
  id: "open",
  name: "Open",
  version: "2.0.0",
  digest: "sha256:2222",
  definition: "open",
  installable: true,
  dependencies: [],
  permissions: [],
  config: [{ name: "mode", type: "string", control: "text" }],
};

const guardEntry = {
  source: "acceptance-catalogue",
  id: "guarded",
  name: "Guarded",
  version: "2.0.0",
  digest: "sha256:3333",
  definition: "guarded",
  installable: true,
  dependencies: [],
  permissions: [],
  config: [{ name: "token", type: "string", control: "text", sensitive: true }],
};

function site(name, definition, phase, available) {
  return {
    namespace: "default",
    name,
    definition,
    phase,
    health: "Healthy",
    conditions: [{ type: "Reconciled", status: "True" }],
    update: available
      ? { available: true, version: "2.0.0", digest: "sha256:2222", installedDigest: "sha256:1111" }
      : { available: false },
  };
}

function stored(name, definition, config) {
  return {
    object: {
      apiVersion: "kos.tsic.top/v1beta1",
      kind: "Application",
      metadata: { name, namespace: "default", resourceVersion: "7" },
      spec: { definitionRef: definition, namespace: "default", config },
    },
  };
}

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
  const routes = {
    ["GET " + pagePath]: {
      status: 200,
      body: appCenterPage(
        [openEntry, guardEntry],
        undefined,
        [site("open-app", "open", "Ready", true), site("guard-app", "guarded", "Ready", true)],
      ),
    },
    ["GET " + openAddress]: { status: 200, body: stored("open-app", "open", { mode: "one" }) },
    ["GET " + guardAddress]: { status: 200, body: stored("guard-app", "guarded", { token: "***", mode: "one" }) },
    ["PUT " + openAddress]: { status: 202, body: { accepted: true } },
  };
  const network = fakeFetch(routes);
  createAppCenter({ document, window, fetch: network.fetch, setInterval: fakeIntervals().setInterval }).start();
  window.deliver({
    origin: consoleOrigin,
    source: window.parent,
    data: { type: "init", token: "window-token", theme: "dark", capabilities: [], expiresAt: "2026-11-13T15:00:00Z" },
  });
  await settle();
  return { document, network, routes };
}

test("可执行升级显示目标与结果，已设置敏感参数的应用不提交且无绕过入口", async () => {
  const { document, network, routes } = await open();
  const installed = document.getElementById("installed");
  assert.match(installed.textContent, /open-app/);
  assert.match(installed.textContent, /guard-app/);
  assert.match(installed.textContent, /2\.0\.0/);

  // The executable upgrade: the target is presented before the submission, and
  // the result is the next page read's phase (KOSD-C-33).
  installed.children[0].children[0].click();
  const panel = document.getElementById("application");
  assert.equal(rowValue(panel, "目标版本"), "2.0.0");
  assert.match(panel.textContent, /当前步骤：升级预览/);

  routes["GET " + pagePath] = {
    status: 200,
    body: appCenterPage(
      [openEntry, guardEntry],
      undefined,
      [site("open-app", "open", "Ready", false), site("guard-app", "guarded", "Ready", true)],
    ),
  };
  buttonWith(panel, "升级到 2.0.0").click();
  await settle();
  const submissions = network.calls.filter((call) => call.method === "PUT");
  assert.equal(submissions.length, 1);
  assert.equal(submissions[0].url, openAddress);
  assert.equal(submissions[0].body.spec.definitionRef, "open");
  assert.deepEqual(submissions[0].body.spec.config, { mode: "one" });
  assert.match(document.getElementById("status").textContent, /升级请求已受理/);
  assert.match(panel.textContent, /当前步骤：升级结果/);
  const result = elementsWithClass(panel, "upgrade-result")[0];
  assert.ok(result, "the panel presents the upgrade result");
  assert.equal(rowValue(result, "目标版本"), "2.0.0");
  assert.equal(rowValue(result, "阶段"), "Ready");

  // The blocked upgrade: the stored sensitive value is served as the mask, so
  // the window names the field and stops without a write, a mask, a guessed
  // default or a confirmation entry (APPSTORE-C-81).
  installed.children[1].children[0].click();
  assert.match(panel.textContent, /升级到 2\.0\.0/);
  buttonWith(panel, "升级到 2.0.0").click();
  await settle();
  assert.match(panel.textContent, /升级被拒绝/);
  assert.match(panel.textContent, /当前步骤：升级阻塞/);
  assert.match(panel.textContent, /token/);
  assert.equal(network.calls.filter((call) => call.method === "PUT").length, 1);
  assert.ok(!JSON.stringify(network.calls).includes("***"), "no request may carry the mask");
  for (const label of ["升级到 2.0.0", "确认", "强制", "绕过"]) {
    assert.equal(buttonWith(panel, label), null, "the blocked application must not offer " + label);
  }
  for (const button of elementsOf(panel, "button")) {
    button.click();
  }
  await settle();
  assert.equal(network.calls.filter((call) => call.method === "PUT").length, 1);
});
