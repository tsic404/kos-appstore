// APPSTORE-C-77 from the window side: the entry detail lists exactly the
// permission set the entry's definition declares, an undeclared permission name
// never appears, an unverifiable declaration stays distinct from an empty one,
// and the window offers no grant or revoke control and submits no plan request
// (APPSTORE-AC-75, APPSTORE-C-77, APPSTORE-C-86, KOSD-C-73).

import assert from "node:assert/strict";
import test from "node:test";

import { createAppCenter } from "../../assets/app.js";
import {
  appCenterPage,
  buttonWith,
  elementsOf,
  fakeDocument,
  fakeElement,
  fakeFetch,
  fakeIntervals,
  fakeWindow,
  rowValue,
  settle,
} from "./harness.js";

const consoleOrigin = "https://console.example.test";
const pagePath = consoleOrigin + "/api/v1/pages/app-center";
const planPath = consoleOrigin + "/api/v1/plan-requests";

// undeclared are permission names in the fixed set that neither application
// declares; none of them may be offered anywhere.
const undeclared = ["clipboard-read", "clipboard-write", "file-selection", "external-link"];

function address() {
  return (
    "https://app-center.kos.tsic.top/app-assets/kos-appstore/app-center/1.0.0/sha256:abc/assets/index.html" +
    "?kos-console=" + encodeURIComponent(consoleOrigin) + "&kos-window=w-1"
  );
}

// notifier declares the notification permission; plain declares none.
const notifier = {
  source: "kos-appstore",
  id: "notifier",
  name: "通知中心",
  version: "1.0.0",
  digest: "sha256:6666",
  definition: "notifier",
  installable: true,
  dependencies: [],
  permissions: ["notifications"],
  config: [],
};

const plain = {
  source: "kos-appstore",
  id: "plain",
  name: "纯静态",
  version: "1.0.0",
  digest: "sha256:7777",
  definition: "plain",
  installable: true,
  dependencies: [],
  permissions: [],
  config: [],
};

// unverifiable carries a declaration the control plane could not verify: the
// projection is null, so the entry is uninstallable and carries its reason.
const unverifiable = {
  source: "kos-appstore",
  id: "invalid",
  name: "无效声明",
  version: "1.0.0",
  digest: "sha256:8888",
  definition: "invalid",
  installable: false,
  reason: '包内容与摘要不一致或定义不合法：permission "notifications" is declared twice',
  dependencies: [],
  permissions: null,
  config: [],
};

async function open() {
  const document = fakeDocument({
    status: fakeElement("p"),
    entries: fakeElement("ul"),
    "entries-empty": fakeElement("p"),
    "entries-no-match": fakeElement("p"),
    installed: fakeElement("ul"),
    "installed-empty": fakeElement("p"),
    detail: fakeElement("div"),
    application: fakeElement("div"),
  });
  const window = fakeWindow(address());
  const network = fakeFetch({
    ["GET " + pagePath]: { status: 200, body: appCenterPage([notifier, plain, unverifiable]) },
    ["POST " + planPath]: { status: 200, body: { plan: {} } },
  });
  createAppCenter({ document, window, fetch: network.fetch, setInterval: fakeIntervals().setInterval }).start();
  window.deliver({
    origin: consoleOrigin,
    source: window.parent,
    data: { type: "init", token: "window-token", theme: "dark", capabilities: [], expiresAt: "2026-12-15T15:00:00Z" },
  });
  await settle();
  return { document, network };
}

test("权限展示__只列出包声明的权限且没有授予撤销或安装入口", async () => {
  const { document, network } = await open();
  const list = document.getElementById("entries");
  const detail = document.getElementById("detail");

  list.children[0].children[0].click();
  assert.match(detail.textContent, /notifications/);
  list.children[1].children[0].click();
  assert.equal(rowValue(detail, "权限"), "未声明权限");

  // Neither the declared nor the empty set names an undeclared permission.
  for (const name of undeclared) {
    assert.doesNotMatch(document.getElementById("entries").textContent, new RegExp(name));
    assert.doesNotMatch(detail.textContent, new RegExp(name));
  }

  // No grant, revoke or install control exists, and the window read is the
  // only request: no plan request leaves the window (APPSTORE-C-86).
  for (const label of ["授予", "撤销", "安装", "提交"]) {
    assert.equal(buttonWith(detail, label), null, "the window must not offer " + label);
  }
  assert.deepEqual(
    elementsOf(detail, "button").filter((button) => /授予|撤销|安装/.test(button.textContent)),
    [],
  );
  assert.deepEqual(network.calls.map((call) => call.method + " " + call.url), ["GET " + pagePath]);
});

test("权限展示__无法验证的声明不显示为未声明且保留不可安装原因", async () => {
  const { document } = await open();
  const list = document.getElementById("entries");
  const detail = document.getElementById("detail");

  assert.match(list.children[2].textContent, /不可安装：包内容与摘要不一致或定义不合法/);
  list.children[2].children[0].click();
  assert.equal(rowValue(detail, "权限"), "无法验证权限");
  assert.match(rowValue(detail, "不可安装") || "", /permission "notifications" is declared twice/);
  assert.doesNotMatch(detail.textContent, /未声明权限/);
  assert.equal(buttonWith(detail, "安装"), null);
});
