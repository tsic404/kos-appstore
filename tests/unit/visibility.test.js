// APPSTORE-C-78 and APPSTORE-C-86 from the window side: the installed list
// renders exactly the applications the reader served for the reading token —
// the window neither adds nor filters one — while the catalogue entry list is
// the same for every identity, because an entry is not an application
// (APPSTORE-AC-76, APPSTORE-C-78, KOSD-C-59, KOSD-C-85).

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
  settle,
} from "./harness.js";

const consoleOrigin = "https://console.example.test";
const pagePath = consoleOrigin + "/api/v1/pages/app-center";
const guidance = "窗口仅供查看；请在控制台页面进行程序管理";

function address() {
  return (
    "https://app-center.kos.tsic.top/app-assets/kos-appstore/app-center/1.0.0/sha256:abc/assets/index.html" +
    "?kos-console=" + encodeURIComponent(consoleOrigin) + "&kos-window=w-1"
  );
}

// web is the entry every identity reads; an entry is not an application, so
// the entries list does not depend on the reading identity (APPSTORE-C-78).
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

const latest = { available: false };
const offered = { available: true, version: "2.0.0", digest: "sha256:2222", installedDigest: "sha256:1111" };

function application(name, update) {
  return {
    namespace: "default",
    name,
    definition: "web",
    phase: "Ready",
    health: "Healthy",
    conditions: [{ type: "Reconciled", status: "True" }],
    update,
  };
}

// open mounts the window against one page answer with row-wise judgements that
// even claim a writable entry; the window must still render read-only rows and
// offer no entry or write (APPSTORE-C-86).
async function open(installed) {
  const rows = installed.map((value) =>
    installedRow(value, {
      writable: true,
      entry: { method: "PUT", path: "/api/v1/resources/Application" },
    }),
  );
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
    ["GET " + pagePath]: { status: 200, body: appCenterPage([web], undefined, installed, [], rows) },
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

function installedNames(document) {
  return document
    .getElementById("installed")
    .children.map((item) => item.children[0].children[0].textContent.trim());
}

test("可见性__已安装列表只含令牌可见应用且四种身份条目列表相同并保持只读", async () => {
  // The owner sees every application; the unlisted member only its own; the
  // listed member two; the guest the application open to guests (KOSD-C-59).
  const owner = await open([application("mine", offered), application("shared", latest), application("open", latest)]);
  const unlisted = await open([application("mine", offered)]);
  const listed = await open([application("mine", offered), application("shared", latest)]);
  const guest = await open([application("open", latest)]);

  assert.deepEqual(installedNames(owner.document), ["mine", "shared", "open"]);
  assert.deepEqual(installedNames(unlisted.document), ["mine"]);
  assert.deepEqual(installedNames(listed.document), ["mine", "shared"]);
  assert.deepEqual(installedNames(guest.document), ["open"]);

  // The entry list is not filtered by application visibility: every identity
  // reads the same catalogue entries (APPSTORE-C-78).
  const entries = [owner, unlisted, listed, guest].map(({ document }) =>
    document.getElementById("entries").textContent,
  );
  for (const text of entries) {
    assert.equal(text, entries[0]);
  }

  // Visibility is the reader's judgement: the window reads the page once and
  // asks for no application list of its own.
  for (const { network } of [owner, unlisted, listed, guest]) {
    assert.deepEqual(network.calls.map((call) => call.method + " " + call.url), ["GET " + pagePath]);
  }

  // Every row is read-only with the fixed guidance and no write entry, even
  // though the projection carried a writable entry.
  const ownerList = owner.document.getElementById("installed");
  for (const item of ownerList.children) {
    assert.match(item.textContent, new RegExp(guidance));
    assert.equal(elementsOf(item, "button").length, 1, "the row's only button selects it for reading");
  }
  const panel = owner.document.getElementById("application");
  ownerList.children[0].children[0].click();
  assert.match(panel.textContent, new RegExp(guidance));
  assert.deepEqual(elementsOf(panel, "button"), []);
});
