// APPSTORE-TC-57 from the window side: the entry detail shows the version,
// dependencies, declared permissions and package digest, an entry whose
// capability is missing offers no install entry and lists the missing
// capability, and the install form is generated from the config structure — a
// submission that misses a required field or leaves the declared range is
// refused with the field and its constraint named, and no application object is
// produced (APPSTORE-AC-28, APPSTORE-C-31, KOSD-C-32).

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
  fieldControl,
  rowValue,
  settle,
} from "./harness.js";

const consoleOrigin = "https://console.example.test";
const pagePath = consoleOrigin + "/api/v1/pages/app-center";
const planPath = consoleOrigin + "/api/v1/plan-requests";
const installPath = consoleOrigin + "/api/v1/resources/Application";

function address() {
  return (
    "https://app-center.kos.tsic.top/app-assets/kos-appstore/app-center/1.0.0/sha256:abc/assets/index.html" +
    "?kos-console=" + encodeURIComponent(consoleOrigin) + "&kos-window=w-1"
  );
}

// wiki is one installable entry whose form the config structure generates: an
// enum, a bounded integer and a switch, with names no shipped application uses.
const wiki = {
  source: "kos-appstore",
  id: "wiki",
  name: "Wiki",
  description: "团队文档",
  version: "1.4.0",
  digest: "sha256:3333",
  definition: "wiki",
  installable: true,
  dependencies: [{ name: "postgres", version: ">=14" }],
  permissions: [],
  config: [
    { name: "cacheMode", type: "enum", control: "select", required: true, enum: ["dev", "prod"], description: "缓存模式" },
    { name: "shardCount", type: "integer", control: "number", required: true, default: "2", minimum: "2", maximum: "4", description: "分片数" },
    { name: "warmup", type: "boolean", control: "switch", default: "true", description: "预热" },
  ],
};

// hub is one entry the catalogue refuses: its declared capability is absent.
const hub = {
  source: "kos-appstore",
  id: "notify-hub",
  name: "通知中心",
  version: "2.0.0",
  digest: "sha256:4444",
  definition: "notify-hub",
  installable: false,
  reason: "缺少必需能力 notify",
  missing: ["notify"],
  dependencies: [{ name: "notify", version: ">=1.0" }],
  permissions: [],
  config: [],
};

// chart is an entry whose parameters came from a Chart: the projection carries
// the typed structure the translation produced, and this fixture also carries
// the raw values object and file name the source had. The surface may render the
// structure and nothing else (APPSTORE-C-83, ADR-007).
const chart = {
  source: "kos-chart",
  id: "chart-wiki",
  name: "Chart Wiki",
  version: "3.0.0",
  digest: "sha256:5555",
  definition: "chart-wiki",
  installable: true,
  dependencies: [],
  permissions: [],
  config: [
    { name: "replicas", type: "integer", control: "number", default: "1", minimum: "1", maximum: "5", description: "副本数" },
    { name: "image", type: "string", control: "text", default: "wiki:3", description: "镜像" },
  ],
  chart: { file: "values.yaml", raw: { "image.tag": "3.0.0" } },
  values: { "image.repository": "wiki" },
};

// native is a native definition: its own structure, with fields no Chart entry
// declares, so a form built from the wrong entry is visible.
const native = {
  source: "kos-native",
  id: "native-store",
  name: "原生存储",
  version: "1.0.0",
  digest: "sha256:6666",
  definition: "native-store",
  installable: true,
  dependencies: [],
  permissions: [],
  config: [
    { name: "volumeSize", type: "integer", control: "number", default: "1", minimum: "1", maximum: "9", description: "容量" },
  ],
};

// plain declares an explicit empty structure: nothing to parameterise, which the
// design allows to go straight to the preview (APPSTORE-C-83).
const plain = {
  source: "kos-native",
  id: "plain",
  name: "无参数服务",
  version: "1.0.0",
  digest: "sha256:7777",
  definition: "plain",
  installable: true,
  dependencies: [],
  permissions: [],
  config: [],
};

// unverifiable is an entry whose declared structure cannot be validated: the
// catalogue refuses it with the reason instead of offering an install path
// (APPSTORE-C-83, "结构缺失或不能转换时显示原因"; APPSTORE-AC-82).
const unverifiable = {
  source: "kos-chart",
  id: "broken-chart",
  name: "损坏的 Chart",
  version: "1.0.0",
  digest: "sha256:8888",
  definition: "broken-chart",
  installable: false,
  reason: "配置结构无法验证：缺少 values.schema.json",
  dependencies: [],
  permissions: [],
  config: [],
};

// open mounts the window over one page answer and completes the handshake. The
// routes object stays addressable, so a case rewrites the plan answer between
// attempts the way the write path answers each submission.
async function open(offers) {
  const routes = {
    ["GET " + pagePath]: { status: 200, body: appCenterPage(offers) },
    ["POST " + planPath]: {
      status: 400,
      body: {
        error: {
          code: "invalid_field",
          message: 'config field "cacheMode": the field is required',
          stage: "validate",
          sideEffects: "none",
        },
      },
    },
    ["POST " + installPath + "?namespace=default"]: {
      status: 202,
      body: { accepted: true, ref: { group: "kos.tsic.top", kind: "Application", namespace: "default", name: "wiki" } },
    },
  };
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
  const network = fakeFetch(routes);
  createAppCenter({ document, window, fetch: network.fetch, setInterval: fakeIntervals().setInterval }).start();
  window.deliver({
    origin: consoleOrigin,
    source: window.parent,
    data: { type: "init", token: "window-token", theme: "dark", capabilities: [], expiresAt: "2026-11-13T15:00:00Z" },
  });
  await settle();
  return { document, window, network, routes };
}

// created returns the requests that submitted an install.
function created(network) {
  return network.calls.filter((call) => call.url.startsWith(installPath));
}

test("条目详情__显示版本、依赖、权限与摘要且不可安装条目没有安装入口", async () => {
  const { document } = await open([wiki, hub]);

  // The list is entries; the refused one carries the missing capability.
  const list = document.getElementById("entries");
  assert.match(list.textContent, /Wiki/);
  assert.match(list.textContent, /1\.4\.0/);
  assert.match(list.textContent, /不可安装：缺少必需能力 notify/);

  // The installable entry's detail shows the version, dependencies, the declared
  // permission set (none here) and the package digest.
  list.children[0].children[0].click();
  const detail = document.getElementById("detail");
  assert.match(detail.textContent, /1\.4\.0/);
  assert.match(detail.textContent, /sha256:3333/);
  assert.match(detail.textContent, /postgres · >=14/);
  assert.match(detail.textContent, /未声明权限/);
  assert.ok(buttonWith(detail, "安装"));

  // The refused entry lists what is missing and offers no install entry.
  list.children[1].children[0].click();
  assert.match(detail.textContent, /缺失能力/);
  assert.match(detail.textContent, /notify/);
  assert.equal(buttonWith(detail, "安装"), null);
});

test("安装表单__由配置结构生成且越界提交在写入前指出字段", async () => {
  const { document, network, routes } = await open([wiki]);

  document.getElementById("entries").children[0].children[0].click();
  buttonWith(document.getElementById("detail"), "安装").click();

  const install = document.getElementById("install");
  const mode = fieldControl(install, "cacheMode");
  assert.equal(mode.tagName, "SELECT");
  assert.deepEqual(
    elementsOf(mode, "option").map((option) => option.value),
    ["", "dev", "prod"],
  );
  const shards = fieldControl(install, "shardCount");
  assert.equal(shards.type, "number");
  assert.equal(shards.value, "2");
  assert.equal(shards.getAttribute("min"), "2");
  assert.equal(shards.getAttribute("max"), "4");
  const warmup = fieldControl(install, "warmup");
  assert.equal(warmup.type, "checkbox");
  assert.equal(warmup.checked, true);
  assert.match(install.textContent, /必填/);
  assert.match(install.textContent, /缓存模式/);
  assert.match(install.textContent, /分片数/);
  // The application envelope is generic; no application field is written down.
  assert.equal(fieldControl(install, "name").value, "wiki");
  assert.equal(fieldControl(install, "namespace").value, "default");

  // A submission that omits the required enum is refused by the write path with
  // the field and the constraint named, and nothing is created.
  mode.value = "";
  buttonWith(install, "预览差异").click();
  await settle();
  assert.match(install.textContent, /cacheMode/);
  assert.match(install.textContent, /required/);
  assert.equal(mode.getAttribute("aria-invalid"), "true");
  assert.doesNotMatch(install.textContent, /安装已提交/);
  assert.equal(created(network).length, 0);

  // An out-of-range value is refused the same way, naming the maximum.
  routes["POST " + planPath] = {
    status: 400,
    body: {
      error: {
        code: "invalid_field",
        message: 'config field "shardCount": the value is above the maximum 4',
        stage: "validate",
        sideEffects: "none",
      },
    },
  };
  mode.value = "prod";
  shards.value = "9";
  buttonWith(install, "预览差异").click();
  await settle();
  assert.match(install.textContent, /shardCount/);
  assert.match(install.textContent, /maximum 4/);
  assert.equal(shards.getAttribute("aria-invalid"), "true");
  assert.equal(mode.getAttribute("aria-invalid"), "false");
  assert.equal(created(network).length, 0);

  // A valid structure is previewed from the plan request; the preview alone
  // creates nothing.
  routes["POST " + planPath] = {
    status: 200,
    body: {
      plan: {
        create: [{ ref: { group: "kos.tsic.top", kind: "Application", namespace: "default", name: "wiki" } }],
        update: [],
        delete: [],
        summary: "1 个对象将被创建",
        warnings: [],
      },
    },
  };
  shards.value = "3";
  buttonWith(install, "预览差异").click();
  await settle();
  assert.match(install.textContent, /1 个对象将被创建/);
  assert.match(install.textContent, /kos\.tsic\.top\/Application\/default\/wiki/);
  assert.equal(created(network).length, 0);

  // The confirmation submits the manifest the preview planned, and the created
  // object is the one the preview listed.
  buttonWith(install, "确认安装").click();
  await settle();
  const submissions = created(network);
  assert.equal(submissions.length, 1);
  assert.equal(submissions[0].url, installPath + "?namespace=default");
  assert.deepEqual(submissions[0].body.spec, {
    definitionRef: "wiki",
    namespace: "default",
    config: { cacheMode: "prod", shardCount: 3, warmup: true },
  });
  assert.match(install.textContent, /安装已提交/);
  assert.match(install.textContent, /kos\.tsic\.top\/Application\/default\/wiki/);
});

// fieldNames lists the controls one form generated, in the structure's order.
function fieldNames(root) {
  return [...elementsOf(root, "input"), ...elementsOf(root, "select")]
    .map((control) => control.dataset.field)
    .filter((name) => Boolean(name));
}

// openEntry opens the detail of one entry in the list and starts its install
// form.
function openEntry(document, at) {
  document.getElementById("entries").children[at].children[0].click();
  buttonWith(document.getElementById("detail"), "安装").click();
  return document.getElementById("install");
}

test("安装表单__两类来源各按自己的结构生成字段且不互混", async () => {
  const { document } = await open([chart, native]);

  // The Chart-sourced entry lays out its own structure: an integer with the
  // declared range and a string, and none of the native entry's field.
  const chartForm = openEntry(document, 0);
  assert.deepEqual(fieldNames(chartForm), ["name", "namespace", "replicas", "image"]);
  assert.equal(fieldControl(chartForm, "replicas").type, "number");
  assert.equal(fieldControl(chartForm, "replicas").value, "1");
  assert.equal(fieldControl(chartForm, "replicas").getAttribute("max"), "5");
  assert.equal(fieldControl(chartForm, "volumeSize"), null);

  // The detail names the source the fields came from, so a reader can tell the
  // Chart declaration from the native one (APPSTORE-C-83).
  assert.equal(rowValue(document.getElementById("detail"), "来源"), "kos-chart");

  // The native entry lays out its own, and none of the Chart entry's: the fields
  // come from the selected source's declaration, never from a shared shape.
  buttonWith(chartForm, "取消").click();
  const nativeForm = openEntry(document, 1);
  assert.deepEqual(fieldNames(nativeForm), ["name", "namespace", "volumeSize"]);
  assert.equal(fieldControl(nativeForm, "volumeSize").type, "number");
  assert.equal(fieldControl(nativeForm, "volumeSize").value, "1");
  assert.equal(fieldControl(nativeForm, "replicas"), null);

  assert.equal(rowValue(document.getElementById("detail"), "来源"), "kos-native");
  assert.equal(fieldControl(nativeForm, "image"), null);
});

test("安装表单__显式空结构可直接预检且提交不带配置", async () => {
  const { document, network, routes } = await open([plain]);
  routes["POST " + planPath] = {
    status: 200,
    body: {
      plan: {
        create: [{ ref: { group: "kos.tsic.top", kind: "Application", namespace: "default", name: "plain" } }],
        update: [],
        delete: [],
        summary: "1 个对象将被创建",
        warnings: [],
      },
    },
  };

  const install = openEntry(document, 0);
  // The surface says the structure has no field instead of showing a blank form.
  assert.match(install.textContent, /没有字段/);
  assert.deepEqual(fieldNames(install), ["name", "namespace"]);

  buttonWith(install, "预览差异").click();
  await settle();
  const planned = network.calls.find((call) => call.method === "POST" && call.url === planPath);
  assert.ok(planned, "the preview takes the plan request");
  // No parameter was declared, so the planned application carries no config —
  // not an empty object the write path would read as a provided value.
  assert.deepEqual(planned.body.objects, [{
    apiVersion: "kos.tsic.top/v1beta1",
    kind: "Application",
    metadata: { name: "plain", namespace: "default" },
    spec: { definitionRef: "plain", namespace: "default" },
  }]);
});

test("安装表单__预检不带原始图表结构且拒绝后保留可修正的输入", async () => {
  const { document, network, routes } = await open([chart]);
  const install = openEntry(document, 0);

  // The fixture carries the raw values and file name a Chart had; the form shows
  // the declared structure and none of the raw material.
  assert.match(install.textContent, /副本数/);
  assert.doesNotMatch(install.textContent, /values\.yaml/);
  assert.doesNotMatch(install.textContent, /image\.tag/);
  assert.doesNotMatch(install.textContent, /image\.repository/);

  // A value the write path refuses returns to be corrected: the field it names is
  // marked and the other non-sensitive input the operator typed is kept.
  routes["POST " + planPath] = {
    status: 400,
    body: {
      error: {
        code: "invalid_field",
        message: 'config field "replicas": the value is above the maximum 5',
        stage: "validate",
        sideEffects: "none",
      },
    },
  };
  fieldControl(install, "image").value = "wiki:3.1";
  fieldControl(install, "replicas").value = "9";
  buttonWith(install, "预览差异").click();
  await settle();
  assert.match(install.textContent, /replicas/);
  assert.match(install.textContent, /maximum 5/);
  assert.equal(fieldControl(install, "replicas").getAttribute("aria-invalid"), "true");
  assert.equal(fieldControl(install, "image").getAttribute("aria-invalid"), "false");
  assert.equal(fieldControl(install, "image").value, "wiki:3.1");
  assert.equal(created(network).length, 0);

  // The corrected preview carries the typed integer of the declared structure and
  // still none of the raw Chart material.
  routes["POST " + planPath] = {
    status: 200,
    body: {
      plan: {
        create: [{ ref: { group: "kos.tsic.top", kind: "Application", namespace: "default", name: "chart-wiki" } }],
        update: [],
        delete: [],
        summary: "1 个对象将被创建",
        warnings: [],
      },
    },
  };
  fieldControl(install, "replicas").value = "3";
  buttonWith(install, "预览差异").click();
  await settle();
  const plans = network.calls.filter((call) => call.method === "POST" && call.url === planPath);
  assert.equal(plans.length, 2, "each preview attempt is one plan request");
  assert.deepEqual(plans[1].body.objects[0].spec.config, { replicas: 3, image: "wiki:3.1" });
  assert.match(install.textContent, /1 个对象将被创建/);
  assert.doesNotMatch(install.textContent, /values\.yaml/);
  assert.doesNotMatch(install.textContent, /image\.tag/);
});

test("安装表单__结构不可验证的条目显示原因且没有安装入口", async () => {
  const { document, network } = await open([unverifiable]);

  // The list keeps the entry with the refusal reason rather than dropping it.
  const list = document.getElementById("entries");
  assert.match(list.textContent, /不可安装：配置结构无法验证：缺少 values\.schema\.json/);

  // Its detail repeats the reason and offers no install entry, so there is no
  // form to generate from a structure the catalogue could not verify.
  list.children[0].children[0].click();
  const detail = document.getElementById("detail");
  assert.match(detail.textContent, /配置结构无法验证：缺少 values\.schema\.json/);
  assert.equal(buttonWith(detail, "安装"), null);
  const install = document.getElementById("install");
  assert.equal(fieldControl(install, "name"), null);
  assert.equal(buttonWith(install, "预览差异"), null);
  assert.equal(created(network).length, 0);
});
