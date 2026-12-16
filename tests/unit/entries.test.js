// APPSTORE-C-86 from the window side: the catalogue read is rendered as
// entries — display information, version, dependencies, install parameter
// structure and package digest — and an entry the catalogue refuses carries its
// reason and missing capabilities. The window is read-only: it renders no
// install control and submits no write (APPSTORE-C-31, APPSTORE-C-24).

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
  settle,
} from "./harness.js";

const consoleOrigin = "https://console.example.test";
const pagePath = consoleOrigin + "/api/v1/pages/app-center";
const writeLabel = /安装|升级|回滚|卸载|变更记录|快捷方式|提交流程/;

// address is the frame address the console builds: the console origin and the
// window instance travel as query values, the rest is the signed asset path.
function address(query = "") {
  return "https://app-center.kos.tsic.top/app-assets/kos-appstore/app-center/1.0.0/sha256:abc/assets/index.html?" + query;
}

function init(token = "window-token") {
  return { type: "init", token, theme: "dark", capabilities: [], expiresAt: "2026-12-15T15:00:00Z" };
}

// redis is one installable entry with a range, a default and a sensitive field.
const redis = {
  source: "kos-appstore",
  id: "redis",
  name: "Redis",
  description: "内存键值存储",
  icon: "redis",
  version: "7.4.0",
  digest: "sha256:1111",
  definition: "redis",
  installable: true,
  dependencies: [],
  permissions: [],
  config: [
    { name: "replicas", type: "integer", control: "number", default: "1", minimum: "1", maximum: "5", description: "副本数" },
    { name: "password", type: "string", control: "text", required: true, sensitive: true },
    { name: "mode", type: "string", enum: ["one", "two"], description: "运行模式" },
  ],
};

// hub is one entry the catalogue refuses: its declared capability is missing.
const hub = {
  source: "kos-appstore",
  id: "notify-hub",
  name: "通知中心",
  description: "向订阅者投递通知",
  version: "2.0.0",
  digest: "sha256:2222",
  definition: "notify-hub",
  installable: false,
  reason: "缺少必需能力 notify",
  missing: ["notify"],
  dependencies: [{ name: "notify", version: ">=1.0", scope: "cluster", optional: true }],
  permissions: ["notifications"],
  config: [],
};

// start mounts the window against one app-center page answer.
function start(entries, { routes = {}, document: mounted } = {}) {
  const document = mounted || fakeDocument({
    status: fakeElement("p"),
    entries: fakeElement("ul"),
    "entries-empty": fakeElement("p"),
    "entries-no-match": fakeElement("p"),
    installed: fakeElement("ul"),
    "installed-empty": fakeElement("p"),
    detail: fakeElement("div"),
    application: fakeElement("div"),
    "entries-search": fakeElement("input"),
    "entries-compatible": fakeElement("input"),
  });
  const window = fakeWindow(address("kos-console=" + encodeURIComponent(consoleOrigin) + "&kos-window=w-1"));
  const network = fakeFetch({
    ["GET " + pagePath]: { status: 200, body: appCenterPage(entries, undefined, [], [], [], "") },
    ...routes,
  });
  const clock = fakeIntervals();
  createAppCenter({ document, window, fetch: network.fetch, setInterval: clock.setInterval }).start();
  return { document, window, network, clock };
}

// pick mounts the window and delivers the console's init, so the page read has
// finished when the case asserts on the rendered nodes.
async function pick(entries, options) {
  const mounted = start(entries, options);
  mounted.window.deliver({ origin: consoleOrigin, source: mounted.window.parent, data: init() });
  await settle();
  return mounted;
}

test("条目呈现__按显示信息版本依赖参数结构与摘要列出条目且不是已安装应用", async () => {
  const { document, window, network, clock } = start([redis, hub]);

  // The app opens the handshake on the origin the frame address names, never on
  // a wildcard.
  assert.deepEqual(window.posted[0], {
    data: { type: "ready", window: "w-1" },
    targetOrigin: consoleOrigin,
  });

  // A message from another origin, or from a source that is not the embedding
  // console, is ignored and reads nothing.
  window.deliver({ origin: "https://elsewhere.example.test", source: window.parent, data: init("forged") });
  window.deliver({ origin: consoleOrigin, source: {}, data: init("forged") });
  assert.equal(network.calls.length, 0);

  window.deliver({ origin: consoleOrigin, source: window.parent, data: init("window-token") });
  await settle();

  // The catalogue read carries the window token and no console cookie.
  assert.deepEqual(network.calls.map((call) => call.method + " " + call.url), ["GET " + pagePath]);
  assert.equal(network.calls[0].headers.Authorization, "Bearer window-token");
  assert.equal(network.calls[0].credentials, "omit");

  const list = document.getElementById("entries");
  assert.match(list.textContent, /Redis/);
  assert.match(list.textContent, /内存键值存储/);
  assert.match(list.textContent, /7\.4\.0/);
  assert.match(list.textContent, /来源 kos-appstore/);
  assert.match(list.textContent, /不可安装：缺少必需能力 notify/);
  // The list is entries, not applications: no installed or running marker.
  assert.doesNotMatch(list.textContent, /已安装|运行中/);
  assert.equal(document.getElementById("entries-empty").hidden, true);

  // Selecting one entry shows its package digest, dependencies and the fields
  // its config structure declares.
  list.children[0].children[0].click();
  const detail = document.getElementById("detail");
  assert.match(detail.textContent, /Redis/);
  assert.match(detail.textContent, /sha256:1111/);
  assert.match(detail.textContent, /replicas/);
  assert.match(detail.textContent, /integer/);
  assert.match(detail.textContent, /默认 1/);
  assert.match(detail.textContent, /最小 1/);
  assert.match(detail.textContent, /最大 5/);
  assert.match(detail.textContent, /password/);
  assert.match(detail.textContent, /必填/);
  assert.match(detail.textContent, /敏感/);
  assert.match(detail.textContent, /mode/);
  assert.match(detail.textContent, /可选值 one\/two/);
  assert.match(detail.textContent, /条目是安装来源/);
  assert.match(detail.textContent, /窗口不提供安装入口/);
  // The window renders no install control anywhere (APPSTORE-C-86).
  assert.equal(buttonWith(detail, "安装"), null);
  assert.deepEqual(
    elementsOf(detail, "button").filter((button) => writeLabel.test(button.textContent)),
    [],
  );

  // A refused entry shows its dependency, the reason and the missing capability.
  list.children[1].children[0].click();
  assert.match(detail.textContent, /notify · >=1\.0 · 集群级 · 可选/);
  assert.match(detail.textContent, /缺失能力/);
  assert.match(detail.textContent, /缺少必需能力 notify/);
  assert.match(detail.textContent, /notifications/);

  // The window reports liveness inside the console's silence window.
  const alive = clock.active();
  assert.equal(alive.length, 1);
  assert.ok(alive[0].milliseconds < 35000, "the liveness report must beat the console's silence window");
  clock.fire();
  assert.deepEqual(window.posted.at(-1), {
    data: { type: "alive", window: "w-1" },
    targetOrigin: consoleOrigin,
  });
});

test("目录筛选__搜索与兼容过滤缩窄列表且不发读取请求", async () => {
  const { document, network } = await pick([redis, hub]);
  const list = document.getElementById("entries");
  const empty = document.getElementById("entries-empty");
  const noMatch = document.getElementById("entries-no-match");
  const search = document.getElementById("entries-search");
  const compatible = document.getElementById("entries-compatible");
  assert.equal(list.children.length, 2);
  assert.equal(noMatch.hidden, true);

  // Search matches a name, an identifier or a source, and a search that
  // matches nothing is distinguishable from a catalogue that is empty.
  search.value = "red";
  search.fire("input");
  assert.equal(list.children.length, 1);
  assert.match(list.textContent, /Redis/);
  assert.equal(empty.hidden, true);
  assert.equal(noMatch.hidden, true);

  search.value = "missing";
  search.fire("input");
  assert.equal(list.children.length, 0);
  assert.equal(empty.hidden, true, "an empty catalogue is not a search with no match");
  assert.equal(noMatch.hidden, false);

  search.value = "";
  search.fire("input");
  compatible.checked = true;
  compatible.fire("change");
  assert.equal(list.children.length, 1);
  assert.match(list.textContent, /Redis/);
  assert.doesNotMatch(list.textContent, /通知中心/);

  // Narrowing the read issues no request: the page read is the only call.
  assert.deepEqual(network.calls.map((call) => call.method + " " + call.url), ["GET " + pagePath]);
});
