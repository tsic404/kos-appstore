// APPSTORE-C-86 from the window side: the iframe application is strictly
// read-only. It shows the instance projection and the fixed guidance
// "窗口仅供查看；请在控制台页面进行程序管理", renders no preflight,
// confirmation, result, record, shortcut or console link, keeps the discovery
// and program-management empty states apart, and never submits a write —
// even when the served projection still carries actions, entries, links or a
// writable row.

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
  installedRow,
  rowValue,
  settle,
} from "./harness.js";

const consoleOrigin = "https://console.example.test";
const pagePath = consoleOrigin + "/api/v1/pages/app-center";
const guidance = "窗口仅供查看；请在控制台页面进行程序管理";
const writeLabel = /安装|升级|回滚|卸载|变更记录|快捷方式|确认|取消/;

function address(query = "kos-console=" + encodeURIComponent(consoleOrigin) + "&kos-window=w-1") {
  return "https://app-center.kos.tsic.top/app-assets/kos-appstore/app-center/1.0.0/sha256:abc/assets/index.html?" + query;
}

function init(token = "window-token", extra = {}) {
  return { type: "init", token, theme: "dark", capabilities: [], expiresAt: "2026-12-15T15:00:00Z", ...extra };
}

function mountNodes() {
  return {
    status: fakeElement("p"),
    entries: fakeElement("ul"),
    "entries-empty": fakeElement("p"),
    "entries-no-match": fakeElement("p"),
    installed: fakeElement("ul"),
    "installed-empty": fakeElement("p"),
    detail: fakeElement("div"),
    application: fakeElement("div"),
  };
}

function instance(namespace, name, overrides = {}) {
  return {
    namespace,
    name,
    definition: "web",
    phase: "Ready",
    health: "Healthy",
    conditions: [{ type: "Reconciled", status: "True" }],
    currentVersion: "2.0.0",
    currentDigest: "sha256:2222",
    previousVersion: "1.1.0",
    previousDigest: "sha256:1111",
    update: { available: false, installedDigest: "sha256:2222" },
    ...overrides,
  };
}

// open mounts one page answer and delivers the console init. `body` is the
// exact projection the case serves, so a case can hand the window a page that
// still names writes.
async function open(body, { window: mountedWindow, document: mountedDocument, token = "window-token" } = {}) {
  const mounts = mountedDocument ? null : mountNodes();
  const document = mountedDocument || fakeDocument(mounts);
  const window = mountedWindow || fakeWindow(address());
  const network = fakeFetch({ ["GET " + pagePath]: { status: 200, body } });
  createAppCenter({ document, window, fetch: network.fetch, setInterval: fakeIntervals().setInterval }).start();
  window.deliver({ origin: consoleOrigin, source: window.parent, data: init(token) });
  await settle();
  return { document, window, network, mounts };
}

// buttons collects every button in the mounted nodes.
function buttons(mounts) {
  return Object.values(mounts).flatMap((node) => elementsOf(node, "button"));
}

test("只读窗口__投影携带动作入口和写入原因时仍不渲染写控件且只发页面读取", async () => {
  const application = instance("apps", "app-i");
  const hostile = {
    id: "app-center",
    title: "应用中心",
    items: [
      {
        id: "entries",
        value: [
          {
            source: "kos-appstore",
            id: "redis",
            name: "Redis",
            version: "7.4.0",
            digest: "sha256:7777",
            definition: "redis",
            installable: true,
            dependencies: [],
            permissions: [],
            config: [],
          },
        ],
        action: "install",
        entry: { method: "POST", path: "/api/v1/resources/Application" },
      },
      {
        id: "installed",
        value: [application],
        rowWise: true,
        rows: [
          {
            value: application,
            writable: true,
            entry: { method: "PUT", path: "/api/v1/resources/Application" },
            reason: "窗口应用令牌仅可读取；写入请使用控制台页面",
            links: {
              rollbackPreflight: "/api/v1/instances/apps/app-i/rollback-preflight",
              uninstallPreflight: "/api/v1/instances/apps/app-i/uninstall-preflight",
              changes: "/api/v1/instances/apps/app-i/changes",
            },
          },
        ],
      },
    ],
    actions: [
      { id: "install", entry: { method: "POST", path: "/api/v1/resources/Application" } },
      { id: "upgrade", entry: { method: "PUT", path: "/api/v1/resources/Application" } },
      { id: "rollback", entry: { method: "POST", path: "/api/v1/action-requests" } },
      { id: "uninstall", entry: { method: "DELETE", path: "/api/v1/resources/Application" } },
    ],
  };

  const { document, network, mounts } = await open(hostile);
  assert.deepEqual(network.calls.map((call) => call.method + " " + call.url), ["GET " + pagePath]);
  assert.deepEqual(
    network.calls.filter((call) => call.method !== "GET"),
    [],
    "the window must not submit a write",
  );

  // Every rendered control only selects an entry or an instance for reading;
  // no install, upgrade, rollback, uninstall, record or console link exists.
  const rendered = buttons(mounts);
  for (const button of rendered) {
    assert.ok(button.dataset.id, "only the list rows are buttons: " + button.textContent);
    assert.doesNotMatch(button.textContent, writeLabel);
  }
  assert.deepEqual(elementsOf(mounts.detail, "button"), []);
  assert.deepEqual(elementsOf(mounts.application, "button"), []);
  assert.deepEqual(
    Object.values(mounts).flatMap((node) => elementsOf(node, "a")),
    [],
    "no clickable console page link is rendered",
  );

  // The fixed guidance replaces the served API reason everywhere it could show.
  const list = document.getElementById("installed");
  assert.match(list.textContent, new RegExp(guidance));
  for (const mountsNode of Object.values(mounts)) {
    assert.doesNotMatch(mountsNode.textContent, /窗口应用令牌仅可读取/);
    assert.doesNotMatch(mountsNode.textContent, /写入请使用控制台页面/);
  }

  list.children[0].children[0].click();
  const panel = document.getElementById("application");
  assert.match(panel.textContent, new RegExp(guidance));
  assert.match(panel.textContent, /apps\/app-i/);
  assert.doesNotMatch(panel.textContent, /rollback-preflight|uninstall-preflight|\/changes/);

  // Selecting the row only redraws the detail: the window still sends nothing
  // but the one page read (APPSTORE-C-86, KOSD-C-85).
  assert.deepEqual(network.calls.map((call) => call.method + " " + call.url), ["GET " + pagePath]);
  assert.deepEqual(network.calls.filter((call) => call.method !== "GET"), []);
});

test("实例行与详情__同名实例按命名空间区分并显示当前与上一成功版本", async () => {
  const alpha = instance("apps", "app-i", { currentVersion: "2.0.0", previousVersion: "1.1.0" });
  const beta = instance("apps2", "app-i", { currentVersion: "3.0.0", previousVersion: "2.9.0" });
  const { document, network } = await open(appCenterPage([], undefined, [alpha, beta]));

  const list = document.getElementById("installed");
  assert.equal(list.children.length, 2);
  assert.match(list.children[0].textContent, /apps · web · 阶段 Ready/);
  assert.match(list.children[0].textContent, /当前版本 2\.0\.0/);
  assert.match(list.children[0].textContent, /上一成功版本 1\.1\.0/);
  assert.match(list.children[1].textContent, /apps2/);
  assert.match(list.children[1].textContent, /当前版本 3\.0\.0/);
  assert.match(list.children[1].textContent, /上一成功版本 2\.9\.0/);
  for (const item of list.children) {
    assert.match(item.textContent, new RegExp(guidance));
  }

  list.children[1].children[0].click();
  const panel = document.getElementById("application");
  assert.equal(rowValue(panel, "实例"), "apps2/app-i");
  assert.equal(rowValue(panel, "当前版本"), "3.0.0");
  assert.equal(rowValue(panel, "上一成功版本"), "2.9.0");
  assert.equal(rowValue(panel, "更新目标"), "—");
  assert.match(panel.textContent, /无可用更新/);
  assert.match(panel.textContent, new RegExp(guidance));
  assert.deepEqual(network.calls.map((call) => call.url), [pagePath]);
});

test("行式缺省__没有rows时按value只读呈现且仍显示固定引导", async () => {
  const application = instance("default", "app");
  const { document } = await open({
    items: [
      { id: "entries", value: [] },
      { id: "installed", value: [application] },
    ],
  });

  const list = document.getElementById("installed");
  assert.equal(list.children.length, 1);
  assert.match(list.textContent, /default\/app|app/);
  assert.match(list.textContent, new RegExp(guidance));
  list.children[0].children[0].click();
  const panel = document.getElementById("application");
  assert.equal(rowValue(panel, "实例"), "default/app");
  assert.equal(rowValue(panel, "当前版本"), "2.0.0");
  assert.deepEqual(elementsOf(panel, "button"), []);
});

test("缺省字段__详情用短横线表示缺失版本并列出条件与更新摘要", async () => {
  const application = instance("default", "app", {
    currentVersion: "",
    currentDigest: "sha256:2222",
    previousVersion: "",
    previousDigest: "",
    conditions: [{ type: "Reconciled", status: "False", reason: "ApplyFailed", message: "回滚失败" }],
    update: { available: true, version: "3.0.0", digest: "sha256:3333", installedDigest: "sha256:2222" },
  });
  const { document } = await open(appCenterPage([], undefined, [application]));
  document.getElementById("installed").children[0].children[0].click();
  const panel = document.getElementById("application");

  assert.equal(rowValue(panel, "当前版本"), "sha256:2222");
  assert.equal(rowValue(panel, "当前摘要"), "sha256:2222");
  assert.equal(rowValue(panel, "更新目标"), "3.0.0");
  assert.equal(rowValue(panel, "上一成功版本"), "—");
  assert.match(panel.textContent, /Reconciled: False · ApplyFailed · 回滚失败/);
  assert.match(panel.textContent, /更新可用/);
  assert.equal(rowValue(panel, "目标摘要"), "sha256:3333");
  assert.equal(rowValue(panel, "当前摘要"), "sha256:2222");
});

test("缺失页面项__没有目录与程序项时给出零计数和两种空态", async () => {
  const { document, network } = await open({});
  assert.equal(document.getElementById("entries").children.length, 0);
  assert.equal(document.getElementById("installed").children.length, 0);
  assert.equal(document.getElementById("entries-empty").hidden, false);
  assert.equal(document.getElementById("installed-empty").hidden, false);
  assert.equal(document.getElementById("entries-empty").textContent, "暂无可见目录条目");
  assert.equal(document.getElementById("installed-empty").textContent, "暂无已安装程序");
  assert.match(document.getElementById("status").textContent, /0 个条目 · 0 个已安装应用/);
  assert.deepEqual(network.calls.map((call) => call.url), [pagePath]);
});

test("读取失败__令牌失效与应答错误给出原因且不渲染数据", async () => {
  const cases = [
    {
      name: "401",
      fetch: async () => ({ ok: false, status: 401, json: async () => ({}) }),
      status: /窗口令牌已失效，请重新打开应用/,
    },
    {
      name: "error message",
      fetch: async () => ({ ok: false, status: 500, json: async () => ({ error: { message: "目录服务不可用" } }) }),
      status: /读取目录失败：目录服务不可用/,
    },
    {
      name: "status fallback",
      fetch: async () => ({ ok: false, status: 503, json: async () => { throw new Error("not json"); } }),
      status: /读取目录失败（503）/,
    },
    {
      name: "unparseable",
      fetch: async () => ({ ok: true, status: 200, json: async () => { throw new Error("broken"); } }),
      status: /读取目录失败：应答无法解析/,
    },
    {
      name: "network",
      fetch: async () => { throw new Error("offline"); },
      status: /读取目录失败，请稍后重试/,
    },
  ];

  for (const scenario of cases) {
    const mounts = mountNodes();
    const document = fakeDocument(mounts);
    const window = fakeWindow(address());
    createAppCenter({ document, window, fetch: scenario.fetch, setInterval: fakeIntervals().setInterval }).start();
    window.deliver({ origin: consoleOrigin, source: window.parent, data: init() });
    await settle();
    assert.match(document.getElementById("status").textContent, scenario.status, scenario.name);
    assert.equal(document.getElementById("entries").children.length, 0, scenario.name);
    assert.equal(document.getElementById("installed").children.length, 0, scenario.name);
    assert.equal(mounts.detail.textContent, "", scenario.name);
    assert.equal(mounts.application.textContent, "", scenario.name);
  }
});

test("启动与令牌__无效地址或令牌不读取并说明原因", async () => {
  // An address that does not parse names no console.
  const badMounts = mountNodes();
  const badDocument = fakeDocument(badMounts);
  const badWindow = fakeWindow("not a url");
  const badNetwork = fakeFetch({});
  createAppCenter({ document: badDocument, window: badWindow, fetch: badNetwork.fetch, setInterval: fakeIntervals().setInterval }).start();
  assert.match(badDocument.getElementById("status").textContent, /窗口地址无效，应用不能启动/);
  assert.deepEqual(badWindow.posted, []);
  assert.equal(badNetwork.calls.length, 0);

  // An address without a usable console origin is refused before any read.
  for (const query of ["kos-window=w-1", "kos-console=http://[bad&kos-window=w-1"]) {
    const mounts = mountNodes();
    const document = fakeDocument(mounts);
    const window = fakeWindow(address(query));
    const network = fakeFetch({});
    createAppCenter({ document, window, fetch: network.fetch, setInterval: fakeIntervals().setInterval }).start();
    assert.match(document.getElementById("status").textContent, /窗口地址没有控制台来源，应用不能启动/);
    assert.deepEqual(window.posted, []);
    assert.equal(network.calls.length, 0);
  }

  // An empty token is refused and reads nothing; a second init is ignored.
  const mounts = mountNodes();
  const document = fakeDocument(mounts);
  const window = fakeWindow(address());
  const network = fakeFetch({ ["GET " + pagePath]: { status: 200, body: appCenterPage([]) } });
  createAppCenter({ document, window, fetch: network.fetch, setInterval: fakeIntervals().setInterval }).start();
  window.deliver({ origin: consoleOrigin, source: window.parent, data: init("") });
  await settle();
  assert.match(document.getElementById("status").textContent, /控制台返回的令牌无效/);
  assert.equal(network.calls.length, 0);
  assert.equal(document.documentElement.dataset.theme, undefined);

  window.deliver({ origin: consoleOrigin, source: window.parent, data: init("window-token", { theme: "" }) });
  await settle();
  window.deliver({ origin: consoleOrigin, source: window.parent, data: init("second-token") });
  await settle();
  assert.equal(network.calls.length, 1, "the window reads once and ignores a repeated init");
  assert.equal(document.documentElement.dataset.theme, undefined);
});
