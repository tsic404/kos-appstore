// APPSTORE-TC-173 from the window side: a valid preflight lists the submitted
// non-sensitive values by the form's own field names, keeps the hierarchy and
// the integer type, never echoes a sensitive value, and a refused submission
// keeps the input for correction (APPSTORE-AC-82, APPSTORE-C-83, KOSD-C-14).

import assert from "node:assert/strict";
import test from "node:test";

import { configValuesSection, createAppCenter } from "../../assets/app.js";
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
} from "./harness.js";

const consoleOrigin = "https://console.example.test";
const pagePath = consoleOrigin + "/api/v1/pages/app-center";
const planPath = consoleOrigin + "/api/v1/plan-requests";
const installPath = consoleOrigin + "/api/v1/resources/Application";
const secret = "nq3v8x-4kz9wd-2m1c7r";

function address() {
  return (
    "https://app-center.kos.tsic.top/app-assets/kos-appstore/app-center/1.0.0/sha256:abc/assets/index.html" +
    "?kos-console=" + encodeURIComponent(consoleOrigin) + "&kos-window=w-1"
  );
}

// wiki is one installable entry whose structure carries an integer, a string, a
// switch and a write-only parameter: the four shapes the preview must tell
// apart.
const wiki = {
  source: "kos-chart",
  id: "wiki",
  name: "Wiki",
  version: "1.0.0",
  digest: "sha256:1111",
  definition: "wiki",
  installable: true,
  dependencies: [],
  permissions: [],
  config: [
    { name: "replicas", type: "integer", control: "number", default: "1", minimum: "1", maximum: "5", description: "副本数" },
    { name: "image", type: "string", control: "text", default: "wiki:1", description: "镜像" },
    { name: "warmup", type: "boolean", control: "switch", default: "true", description: "预热" },
    { name: "adminPassword", type: "string", control: "text", required: true, sensitive: true, description: "管理员口令" },
  ],
};

// plain declares an explicit empty structure: there is no value to list.
const plain = {
  source: "kos-native",
  id: "plain",
  name: "无参数服务",
  version: "1.0.0",
  digest: "sha256:2222",
  definition: "plain",
  installable: true,
  dependencies: [],
  permissions: [],
  config: [],
};

// planAnswer is the plan request's answer for one created application: the
// answer carries differences and a summary, never the typed values
// (KOSD-C-62).
function planAnswer(name) {
  return {
    status: 200,
    body: {
      plan: {
        create: [{ ref: { group: "kos.tsic.top", kind: "Application", namespace: "default", name } }],
        update: [],
        delete: [],
        summary: "1 个对象将被创建",
        warnings: [],
      },
    },
  };
}

// open mounts the window over one catalogue entry and completes the handshake.
// The routes object stays addressable so a case rewrites the plan answer between
// attempts, the way the write path answers each submission.
async function open(entry) {
  const routes = {
    ["GET " + pagePath]: { status: 200, body: appCenterPage([entry]) },
    ["POST " + planPath]: planAnswer(entry.id),
  };
  const document = fakeDocument({
    status: fakeElement("p"),
    entries: fakeElement("ul"),
    "entries-empty": fakeElement("p"),
    "entries-search": fakeElement("input"),
    "entries-compatible": fakeElement("input"),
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
  return { document, network, routes };
}

// openInstall selects the only entry and starts its install form.
function openInstall(document) {
  document.getElementById("entries").children[0].children[0].click();
  buttonWith(document.getElementById("detail"), "安装").click();
  return document.getElementById("install");
}

// previewSection returns the rendered "将提交的配置" section, or null.
function previewSection(install) {
  const heading = elementsOf(install, "h4").find((candidate) => candidate.textContent === "将提交的配置");
  return heading ? heading.parentNode : null;
}

// childWithClass returns the direct child of one element that carries a class.
function childWithClass(element, className) {
  return element.children.find((child) => String(child.className || "").split(/\s+/).includes(className)) || null;
}

// configRow reads one rendered value row: its field name, the leaf text when the
// value is a leaf, and the nested list when the value is an object or array.
function configRow(item) {
  const label = childWithClass(item, "config-name");
  const value = childWithClass(item, "config-value");
  const list = item.children.find((child) => child.tagName === "UL") || null;
  return {
    name: label ? label.textContent.replace(/：$/, "") : "",
    value: value ? value.textContent : null,
    list,
  };
}

// configRows reads the direct rows of one config list.
function configRows(list) {
  return list ? [...list.children].map(configRow) : [];
}

// topList returns the first config list below one preview section.
function topList(section) {
  return elementsOf(section, "ul").find((candidate) => String(candidate.className || "").split(/\s+/).includes("config-values")) || null;
}

test("预检配置值__按表单字段名呈现整数与字符串且不展开敏感项", async () => {
  const { document } = await open(wiki);
  const install = openInstall(document);
  fieldControl(install, "name").value = "wiki";
  fieldControl(install, "replicas").value = "3";
  fieldControl(install, "image").value = "wiki:3.1";
  const password = fieldControl(install, "adminPassword");
  password.value = secret;
  password.fire("input");

  buttonWith(install, "预览差异").click();
  await settle();

  const section = previewSection(install);
  assert.ok(section, "the confirmation lists the submitted configuration");
  const rows = configRows(topList(section)).map((row) => [row.name, row.value]);
  // The integer stays bare and the string stays quoted, so the two types do not
  // read alike; the switch keeps its boolean. The field names are the form's,
  // not the structure's descriptions.
  assert.deepEqual(rows, [
    ["replicas", "3"],
    ["image", '"wiki:3.1"'],
    ["warmup", "true"],
  ]);
  assert.doesNotMatch(section.textContent, /副本数/);

  // A sensitive parameter is never listed, whatever the operator typed; the
  // write-only surface reports only that it is set.
  assert.doesNotMatch(section.textContent, /adminPassword/);
  assert.doesNotMatch(section.textContent, new RegExp(secret));
  assert.match(install.textContent, /adminPassword：已设置/);
  assert.doesNotMatch(install.textContent, new RegExp(secret));
});

test("配置值层级__嵌套对象与数组按字段层级呈现并保留整数类型", () => {
  const document = { createElement: (tag) => fakeElement(tag) };
  const config = {
    resources: { limits: { cpu: 2, memory: "512Mi" }, enabled: true },
    tags: ["alpha", "beta"],
    empty: {},
    blank: [],
    nullable: null,
    adminPassword: secret,
  };

  const section = configValuesSection(document, config, ["adminPassword"]);
  const rows = configRows(topList(section));

  // The top level keeps the submitted field names and drops the sensitive one.
  assert.deepEqual(rows.map((row) => row.name), ["resources", "tags", "empty", "blank", "nullable"]);
  assert.doesNotMatch(section.textContent, new RegExp(secret));

  // The nested object stays nested: the parent row carries no leaf text, and its
  // child list names the nested fields with their typed values.
  assert.equal(rows[0].value, null);
  const resources = configRows(rows[0].list);
  assert.deepEqual(resources.map((row) => row.name), ["limits", "enabled"]);
  assert.equal(resources[1].value, "true");
  const limits = configRows(resources[0].list);
  assert.deepEqual(limits.map((row) => [row.name, row.value]), [
    ["cpu", "2"],
    ["memory", '"512Mi"'],
  ]);

  // An array keeps its items under the field that names it.
  const tags = configRows(rows[1].list);
  assert.deepEqual(tags.map((row) => [row.name, row.value]), [
    ["0", '"alpha"'],
    ["1", '"beta"'],
  ]);

  // An empty container keeps its braces instead of disappearing or reading as
  // text, and a null stays the JSON literal.
  assert.equal(rows[2].value, "{}");
  assert.equal(rows[3].value, "[]");
  assert.equal(rows[4].value, "null");
});

test("预检配置值__空结构显示无且提交不带配置", async () => {
  const { document, network } = await open(plain);
  const install = openInstall(document);

  buttonWith(install, "预览差异").click();
  await settle();

  const section = previewSection(install);
  assert.ok(section, "the confirmation still names the configuration section");
  assert.equal(section.textContent, "将提交的配置无");
  assert.equal(topList(section), null);

  const planned = network.calls.find((call) => call.method === "POST" && call.url === planPath);
  assert.ok(planned, "the preview takes the plan request");
  // No parameter was declared, so the plan request carries no config at all.
  assert.deepEqual(planned.body.objects[0].spec, { definitionRef: "plain", namespace: "default" });
});

test("预检拒绝__保留输入且修正后呈现类型化取值", async () => {
  const { document, network, routes } = await open(wiki);
  const install = openInstall(document);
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

  fieldControl(install, "name").value = "wiki";
  fieldControl(install, "replicas").value = "9";
  fieldControl(install, "image").value = "wiki:3.1";
  buttonWith(install, "预览差异").click();
  await settle();

  // The refusal returns to the form with the non-sensitive input still there,
  // and no confirmation is rendered from a refused plan.
  assert.match(install.textContent, /replicas/);
  assert.match(install.textContent, /maximum 5/);
  assert.equal(fieldControl(install, "replicas").value, "9");
  assert.equal(fieldControl(install, "image").value, "wiki:3.1");
  assert.equal(previewSection(install), null);
  assert.equal(network.calls.filter((call) => call.url.startsWith(installPath)).length, 0);

  // The corrected submission previews the typed values it will submit.
  routes["POST " + planPath] = planAnswer("wiki");
  fieldControl(install, "replicas").value = "2";
  buttonWith(install, "预览差异").click();
  await settle();
  const rows = configRows(topList(previewSection(install))).map((row) => [row.name, row.value]);
  assert.deepEqual(rows, [
    ["replicas", "2"],
    ["image", '"wiki:3.1"'],
    ["warmup", "true"],
  ]);
});

