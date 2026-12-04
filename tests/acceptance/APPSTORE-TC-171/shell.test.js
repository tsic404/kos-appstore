// APPSTORE-TC-171 from the window side: a search with no match is a distinct
// state from the empty catalogue, an unreadable source and a missing dependency
// stay visible without an install entry, and the compatible entry walks through
// parameters, preflight, confirmation and the completed install result without
// revealing a sensitive value (APPSTORE-AC-80, APPSTORE-C-31, APPSTORE-C-76,
// APPSTORE-C-82, APPSTORE-TC-171).

import assert from "node:assert/strict";
import test from "node:test";

import { createAppCenter } from "../../../assets/app.js";
import {
  appCenterPage,
  buttonWith,
  elementsOf,
  fakeDocument,
  fakeElement,
  fakeFetch,
  fakeIntervals,
  fakeWindow,
  fieldControl,
  settle,
} from "../../shell/harness.js";

const consoleOrigin = "https://console.example.test";
const pagePath = consoleOrigin + "/api/v1/pages/app-center";
const planPath = consoleOrigin + "/api/v1/plan-requests";
const installPath = consoleOrigin + "/api/v1/resources/Application";
const secret = "hzn4vq-2pktlm-9z6b8e-1x0w";

function address() {
  return (
    "https://app-center.kos.tsic.top/app-assets/kos-appstore/app-center/1.0.0/sha256:abc/assets/index.html" +
    "?kos-console=" + encodeURIComponent(consoleOrigin) + "&kos-window=w-1"
  );
}

const wiki = {
  source: "acceptance-catalogue",
  id: "wiki",
  name: "Wiki",
  version: "1.0.0",
  digest: "sha256:1111",
  definition: "wiki",
  installable: true,
  dependencies: [],
  permissions: [],
  config: [
    { name: "mode", type: "string", control: "text", required: true },
    { name: "token", type: "string", control: "text", sensitive: true },
  ],
};

const missing = {
  source: "acceptance-catalogue",
  id: "gpu",
  name: "GPU",
  version: "1.0.0",
  digest: "sha256:2222",
  definition: "gpu",
  installable: false,
  reason: "缺少依赖：acceptance.absent",
  missing: ["acceptance.absent"],
  dependencies: [{ name: "acceptance.absent", version: "v1" }],
  permissions: [],
  config: [],
};

const unreadable = {
  source: "acceptance-catalogue",
  id: "torn",
  name: "Torn",
  version: "1.0.0",
  digest: "sha256:3333",
  definition: "torn",
  installable: false,
  reason: "包内容与摘要不一致或定义不合法：包摘要不匹配",
  dependencies: [],
  permissions: [],
  config: [],
};

const installed = {
  namespace: "default",
  name: "notes",
  definition: "wiki",
  phase: "Ready",
  health: "Healthy",
  conditions: [{ type: "Reconciled", status: "True" }],
  update: { available: false },
};

async function open() {
  const noMatch = fakeElement("p");
  noMatch.textContent = "没有匹配的条目；可调整搜索或筛选条件。";
  const document = fakeDocument({
    status: fakeElement("p"),
    entries: fakeElement("ul"),
    "entries-empty": fakeElement("p"),
    "entries-no-match": noMatch,
    "entries-search": fakeElement("input"),
    "entries-compatible": fakeElement("input"),
    installed: fakeElement("ul"),
    "installed-empty": fakeElement("p"),
    detail: fakeElement("div"),
    application: fakeElement("div"),
    install: fakeElement("div"),
  });
  const window = fakeWindow(address());
  const routes = {
    ["GET " + pagePath]: { status: 200, body: appCenterPage([wiki, missing, unreadable]) },
    ["POST " + planPath]: {
      status: 200,
      body: {
        plan: {
          create: [{ ref: { group: "kos.tsic.top", kind: "Application", namespace: "default", name: "notes" } }],
          update: [],
          delete: [],
          summary: "1 个对象将被创建",
          warnings: [],
        },
      },
    },
    ["POST " + installPath + "?namespace=default"]: {
      status: 202,
      body: { ref: { group: "kos.tsic.top", kind: "Application", namespace: "default", name: "notes" } },
    },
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

// rendered is the text the operator can read; input values are not text.
function rendered(document) {
  return ["entries", "detail", "install", "installed", "application"]
    .map((id) => document.getElementById(id).textContent)
    .join("\n");
}

test("无匹配、来源不可读与缺依赖可区分，兼容条目走到安装完成", async () => {
  const { document, network, routes } = await open();
  const entries = document.getElementById("entries");
  assert.equal(entries.children.length, 3);
  assert.match(entries.textContent, /Torn/);
  assert.match(entries.textContent, /不可安装：包内容与摘要不一致/);

  // A search that matches nothing is its own state, not the empty catalogue.
  const search = document.getElementById("entries-search");
  search.value = "zzz";
  search.fire("input");
  assert.equal(entries.children.length, 0);
  assert.equal(document.getElementById("entries-no-match").hidden, false);
  assert.match(document.getElementById("entries-no-match").textContent, /没有匹配/);
  assert.equal(document.getElementById("entries-empty").hidden, true);

  // Clearing the query restores the readable entries beside the refused ones.
  search.value = "";
  search.fire("input");
  assert.equal(entries.children.length, 3);

  // The compatibility filter hides only the refused entries.
  const compatible = document.getElementById("entries-compatible");
  compatible.checked = true;
  compatible.fire("change");
  assert.equal(entries.children.length, 1);
  assert.match(entries.textContent, /Wiki/);
  compatible.checked = false;
  compatible.fire("change");

  // The missing-dependency detail states the reason and offers no install entry
  // (APPSTORE-C-82).
  const detail = document.getElementById("detail");
  entries.children[1].children[0].click();
  assert.match(detail.textContent, /缺少依赖：acceptance\.absent/);
  assert.equal(buttonWith(detail, "安装"), null);
  assert.equal(buttonWith(detail, "确认"), null);

  // The compatible entry walks the declared steps.
  entries.children[0].children[0].click();
  const install = document.getElementById("install");
  buttonWith(detail, "安装").click();
  assert.match(install.textContent, /当前步骤：参数与预检/);
  assert.equal(fieldControl(install, "name").value, "wiki");
  fieldControl(install, "name").value = "notes";
  fieldControl(install, "mode").value = "prod";
  fieldControl(install, "token").value = secret;
  assert.doesNotMatch(rendered(document), new RegExp(secret));

  buttonWith(install, "预览差异").click();
  await settle();
  assert.match(install.textContent, /当前步骤：确认安装/);
  assert.match(install.textContent, /1 个对象将被创建/);
  assert.doesNotMatch(rendered(document), new RegExp(secret));
  assert.equal(network.calls.filter((call) => call.method === "POST" && call.url.startsWith(installPath)).length, 0);

  // The completed install is the next page read; acceptance and completion are
  // shown apart (APPSTORE-C-76, KOSD-C-33).
  routes["GET " + pagePath] = { status: 200, body: appCenterPage([wiki, missing, unreadable], undefined, [installed]) };
  buttonWith(install, "确认安装").click();
  await settle();
  assert.match(install.textContent, /当前步骤：安装结果/);
  assert.match(install.textContent, /安装已提交/);
  assert.match(install.textContent, /安装完成：阶段 Ready/);
  assert.doesNotMatch(rendered(document), new RegExp(secret));
  const submissions = network.calls.filter((call) => call.method === "POST" && call.url.startsWith(installPath));
  assert.equal(submissions.length, 1);
  assert.deepEqual(submissions[0].body.metadata, { name: "notes", namespace: "default" });
  assert.match(document.getElementById("installed").textContent, /notes/);
});
