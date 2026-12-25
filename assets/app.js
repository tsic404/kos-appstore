// App-center iframe window: the application side of the KOSD-C-75 handshake and
// a strictly read-only view of the app-center page projection (APPSTORE-C-86,
// KOSD-C-85). The window renders the catalogue entries and the installed
// instances the application token may read; it never offers an install,
// upgrade, rollback, uninstall, shortcut or change-record control, never reads
// an operation preflight or history route, and submits no write.
//
// The program-management actions live on the app center console page
// (APPSTORE-C-84). Each visible instance carries the fixed guidance
// "窗口仅供查看；请在控制台页面进行程序管理" instead of the control plane's
// read-only reason, and no clickable path to the console page is rendered.
//
// The console origin and the window instance arrive in the frame address, so
// every report goes to one concrete origin and never to a wildcard; the
// application token stays in this closure and is never persisted.

// The message names the console channel uses (KOSD-C-75).
const READY_MESSAGE = "ready";
const ALIVE_MESSAGE = "alive";
const INIT_MESSAGE = "init";

// ALIVE_INTERVAL_MS stays well under the console's silence window, so a running
// window never looks stopped (DASH-C-74).
const ALIVE_INTERVAL_MS = 15000;

// PAGE_PATH is the app-center page projection the application token may read
// (KOSD-C-85, APPSTORE-C-31).
const PAGE_PATH = "/api/v1/pages/app-center";
// ENTRIES_ITEM and INSTALLED_ITEM are the page items the window renders.
const ENTRIES_ITEM = "entries";
const INSTALLED_ITEM = "installed";
// DEFAULT_NAMESPACE keys an instance that carries no namespace.
const DEFAULT_NAMESPACE = "default";

// The fixed read-only guidance and the two empty states APPSTORE-C-86 and
// APPSTORE-C-84 name.
const GUIDANCE = "窗口仅供查看；请在控制台页面进行程序管理";
const ENTRIES_EMPTY = "暂无可见目录条目";
const INSTALLED_EMPTY = "暂无已安装程序";

// createAppCenter binds the window to one document, one frame window and one
// fetch. Every dependency is injected so the handshake and the read-only views
// can be exercised without a browser.
export function createAppCenter({
  document: doc,
  window: frame,
  fetch: read = globalThis.fetch,
  setInterval: startInterval = globalThis.setInterval,
}) {
  const state = {
    consoleOrigin: "",
    windowId: "",
    token: "",
    entries: [],
    selectedId: "",
    installed: [],
    selectedKey: "",
    query: "",
    compatibleOnly: false,
  };

  const elements = {
    status: doc.getElementById("status"),
    entries: doc.getElementById("entries"),
    entriesEmpty: doc.getElementById("entries-empty"),
    detail: doc.getElementById("detail"),
    installed: doc.getElementById("installed"),
    installedEmpty: doc.getElementById("installed-empty"),
    application: doc.getElementById("application"),
    search: doc.getElementById("entries-search"),
    compatible: doc.getElementById("entries-compatible"),
    noMatch: doc.getElementById("entries-no-match"),
  };

  // The search and compatibility controls narrow the catalogue read the page
  // already carries; they never issue a read of their own (APPSTORE-C-82).
  if (elements.search) {
    elements.search.addEventListener("input", (event) => {
      state.query = event && event.target ? String(event.target.value || "") : "";
      renderEntries();
    });
  }
  if (elements.compatible) {
    elements.compatible.addEventListener("change", () => {
      state.compatibleOnly = Boolean(elements.compatible.checked);
      renderEntries();
    });
  }

  const buttons = new Map();
  const applicationButtons = new Map();
  let alive = 0;

  // start resolves the console from the frame address and opens the handshake.
  // An address without the console origin names no permissible target, so the
  // window reports why it cannot start instead of posting into the dark.
  function start() {
    const search = addressSearch(frame.location && frame.location.href);
    if (!search) {
      setStatus("窗口地址无效，应用不能启动", true);
      return;
    }
    state.consoleOrigin = originOf(search.get("kos-console"));
    state.windowId = (search.get("kos-window") || "").trim();
    if (!state.consoleOrigin) {
      setStatus("窗口地址没有控制台来源，应用不能启动", true);
      return;
    }
    frame.addEventListener("message", receive);
    frame.parent.postMessage(envelope(READY_MESSAGE), state.consoleOrigin);
  }

  // receive judges one inbound message: only an init from the console that
  // embedded this window is accepted, and only once (KOSD-C-75).
  function receive(event) {
    if (!event || event.origin !== state.consoleOrigin || event.source !== frame.parent) {
      return;
    }
    const data = event.data;
    if (!data || data.type !== INIT_MESSAGE || state.token) {
      return;
    }
    if (typeof data.token !== "string" || data.token === "") {
      setStatus("控制台返回的令牌无效", true);
      return;
    }
    state.token = data.token;
    if (typeof data.theme === "string" && data.theme !== "") {
      doc.documentElement.dataset.theme = data.theme;
    }
    armAlive();
    void loadPage();
  }

  // armAlive reports the window as running for as long as the console listens;
  // the console ends the frame on its own when the token expires.
  function armAlive() {
    if (alive) {
      return;
    }
    alive = startInterval(() => frame.parent.postMessage(envelope(ALIVE_MESSAGE), state.consoleOrigin), ALIVE_INTERVAL_MS);
  }

  function envelope(type) {
    const message = { type };
    if (state.windowId) {
      message.window = state.windowId;
    }
    return message;
  }

  // loadPage reads the app-center page once. It sends the window token and no
  // console cookie, takes the entries item and the row-wise installed item, and
  // ignores every action, entry and links key the projection may carry: the
  // window has no write path (APPSTORE-C-86, KOSD-C-85).
  async function loadPage() {
    setStatus("正在读取目录…");
    let response;
    try {
      response = await read(`${state.consoleOrigin}${PAGE_PATH}`, {
        headers: { Authorization: `Bearer ${state.token}` },
        credentials: "omit",
      });
    } catch {
      setStatus("读取目录失败，请稍后重试", true);
      return;
    }
    if (response.status === 401) {
      setStatus("窗口令牌已失效，请重新打开应用", true);
      return;
    }
    if (!response.ok) {
      setStatus(await failureText(response), true);
      return;
    }
    let body;
    try {
      body = await response.json();
    } catch {
      setStatus("读取目录失败：应答无法解析", true);
      return;
    }
    const items = body && Array.isArray(body.items) ? body.items : [];
    const entriesItem = items.find((candidate) => candidate && candidate.id === ENTRIES_ITEM);
    const installedItem = items.find((candidate) => candidate && candidate.id === INSTALLED_ITEM);
    state.entries = entriesItem && Array.isArray(entriesItem.value) ? entriesItem.value : [];
    state.installed = installedRowsOf(installedItem);
    renderEntries();
    renderInstalled();
    setStatus(`${state.entries.length} 个条目 · ${state.installed.length} 个已安装应用`);
  }

  // installedRowsOf reads the row-wise installed item (KOSD-C-53,
  // APPSTORE-C-84). A projection that carries no rows falls back to its values
  // so the window shows what the reader served instead of an invented empty
  // list; the window marks every row read-only either way.
  function installedRowsOf(item) {
    if (!item) {
      return [];
    }
    if (Array.isArray(item.rows)) {
      return item.rows.filter((row) => row && row.value && typeof row.value === "object");
    }
    const values = Array.isArray(item.value) ? item.value : [];
    return values.filter((value) => value && typeof value === "object").map((value) => ({ value }));
  }

  // instanceKey distinguishes same-name instances by namespace (APPSTORE-C-84).
  function instanceKey(application) {
    return `${application.namespace || DEFAULT_NAMESPACE}/${application.name || ""}`;
  }

  function rowOf(key) {
    return state.installed.find((candidate) => instanceKey(candidate.value) === key) || null;
  }

  // versionText names a baseline by its catalogue version when one is offered,
  // and by the package digest the object stored otherwise (KOSD-C-34).
  function versionText(version, digest) {
    if (version) {
      return version;
    }
    if (digest) {
      return digest;
    }
    return "—";
  }

  // currentDigestOf reads the applied baseline from the instance or, when the
  // reader carries only the update view, from the update's installed digest.
  function currentDigestOf(application) {
    if (application.currentDigest) {
      return application.currentDigest;
    }
    return application.update && application.update.installedDigest ? application.update.installedDigest : "";
  }

  // failureText keeps the control plane's own reason readable instead of
  // replacing it with a status code (APPSTORE-C-24).
  async function failureText(response) {
    try {
      const body = await response.json();
      const message = body && body.error && body.error.message;
      if (typeof message === "string" && message !== "") {
        return `读取目录失败：${message}`;
      }
    } catch {
      // The status code below is the fallback when the body is not readable.
    }
    return `读取目录失败（${response.status}）`;
  }

  // renderEntries lays the catalogue out as entries; an entry nothing offers
  // any more is dropped with the read that returned it, so a removed source
  // leaves no stale row (APPSTORE-C-24). An entry the catalogue refuses stays
  // with its reason and missing capabilities; no install control is rendered.
  function renderEntries() {
    const query = state.query.trim().toLowerCase();
    const visible = state.entries.filter((entry) => {
      if (state.compatibleOnly && !entry.installable) {
        return false;
      }
      if (query === "") {
        return true;
      }
      return [entry.name, entry.id, entry.source].some((value) =>
        String(value || "").toLowerCase().includes(query),
      );
    });
    elements.entries.replaceChildren();
    buttons.clear();
    elements.entriesEmpty.textContent = ENTRIES_EMPTY;
    elements.entriesEmpty.hidden = state.entries.length !== 0;
    if (elements.noMatch) {
      elements.noMatch.hidden = state.entries.length === 0 || visible.length !== 0;
    }
    for (const entry of visible) {
      const item = doc.createElement("li");
      const button = doc.createElement("button");
      button.type = "button";
      button.className = "entry";
      button.dataset.id = entry.id;

      const name = doc.createElement("h3");
      name.textContent = entry.name || entry.id;
      button.append(name);

      if (entry.description) {
        const description = doc.createElement("p");
        description.className = "description";
        description.textContent = entry.description;
        button.append(description);
      }

      const meta = doc.createElement("p");
      meta.textContent = `${entry.version || "—"} · 来源 ${entry.source || "—"}`;
      button.append(meta);

      if (!entry.installable) {
        const blocked = doc.createElement("p");
        blocked.className = "blocked";
        blocked.textContent = `不可安装：${entry.reason || "原因未知"}`;
        button.append(blocked);
      }

      button.addEventListener("click", () => selectEntry(entry.id));
      item.append(button);
      elements.entries.append(item);
      buttons.set(entry.id, button);
    }
    showSelection();
  }

  function selectEntry(id) {
    state.selectedId = id;
    showSelection();
  }

  // showSelection keeps the detail on the selected entry and drops it when the
  // read no longer carries that entry.
  function showSelection() {
    const entry = state.entries.find((candidate) => candidate.id === state.selectedId);
    if (!entry) {
      state.selectedId = "";
      elements.detail.replaceChildren(placeholder());
      return;
    }
    for (const [id, button] of buttons) {
      button.setAttribute("aria-current", String(id === entry.id));
    }
    elements.detail.replaceChildren(...renderDetail(entry));
  }

  function placeholder() {
    const empty = doc.createElement("p");
    empty.className = "empty";
    empty.textContent = "选择一个条目查看版本、依赖、参数结构与摘要。";
    return empty;
  }

  // renderInstalled lays the program-management rows out from the reader's
  // projection: the instance, its current version and phase, the update target
  // and the previous successful version. Every row is read-only and carries the
  // fixed guidance; the window shows neither a served reason nor an entry,
  // link, action or confirmation control (APPSTORE-C-86).
  function renderInstalled() {
    elements.installed.replaceChildren();
    applicationButtons.clear();
    elements.installedEmpty.textContent = INSTALLED_EMPTY;
    elements.installedEmpty.hidden = state.installed.length !== 0;
    if (state.installed.length === 0) {
      showApplication();
      return;
    }
    for (const served of state.installed) {
      const application = served.value;
      const key = instanceKey(application);
      const item = doc.createElement("li");
      const button = doc.createElement("button");
      button.type = "button";
      button.className = "entry";
      button.dataset.id = key;
      button.setAttribute("aria-label", `${key} 的只读详情`);

      const name = doc.createElement("h3");
      name.textContent = application.name || "—";
      button.append(name);

      const meta = doc.createElement("p");
      meta.textContent = `${application.namespace || "—"} · ${application.definition || "—"} · 阶段 ${application.phase || "—"}`;
      button.append(meta);

      const versions = doc.createElement("p");
      versions.className = "instance-versions";
      versions.textContent = `当前版本 ${versionText(application.currentVersion, currentDigestOf(application))} · 上一成功版本 ${versionText(application.previousVersion, application.previousDigest)}`;
      button.append(versions);

      if (application.update && application.update.available) {
        const notice = doc.createElement("p");
        notice.className = "update-available";
        notice.textContent = `更新可用：${application.update.version || "目标版本"}`;
        button.append(notice);
      }

      const guidance = doc.createElement("p");
      guidance.className = "read-only";
      guidance.textContent = GUIDANCE;
      button.append(guidance);

      button.addEventListener("click", () => selectApplication(key));
      item.append(button);
      elements.installed.append(item);
      applicationButtons.set(key, button);
    }
    showApplication();
  }

  function selectApplication(key) {
    state.selectedKey = key;
    showApplication();
  }

  // showApplication keeps the detail on the selected instance and drops it when
  // the read no longer carries that instance.
  function showApplication() {
    const served = rowOf(state.selectedKey);
    for (const [key, button] of applicationButtons) {
      button.setAttribute("aria-current", String(served !== null && key === instanceKey(served.value)));
    }
    if (!served) {
      state.selectedKey = "";
      elements.application.replaceChildren(applicationPlaceholder());
      return;
    }
    elements.application.replaceChildren(...applicationNodes(served));
  }

  function applicationPlaceholder() {
    const empty = doc.createElement("p");
    empty.className = "empty";
    empty.textContent = "选择一个已安装程序查看实例、版本与状态。";
    return empty;
  }

  // applicationNodes shows one instance from the served value: the application
  // object's own phase, health and conditions, both successful baselines and
  // the update target. The panel ends with the fixed read-only guidance; no
  // action, preflight, result or record entry exists here (APPSTORE-C-86).
  function applicationNodes(served) {
    const application = served.value;
    const update = application.update || {};
    const list = doc.createElement("dl");
    const row = (label, value) => {
      const term = doc.createElement("dt");
      term.textContent = label;
      const description = doc.createElement("dd");
      description.append(value);
      list.append(term, description);
    };

    row("实例", text(instanceKey(application)));
    row("名称", text(application.name || "—"));
    row("命名空间", text(application.namespace || "—"));
    row("定义", text(application.definition || "—"));
    row("阶段", text(application.phase || "—"));
    row("健康", text(application.health || "—"));
    row("当前版本", text(versionText(application.currentVersion, currentDigestOf(application))));
    row("当前摘要", text(currentDigestOf(application) || "—"));
    row("更新目标", text(update.available ? versionText(update.version, update.digest) : "—"));
    row("上一成功版本", text(versionText(application.previousVersion, application.previousDigest)));
    row("条件", conditionList(application.conditions));

    const nodes = [list];
    if (update.available) {
      nodes.push(updateSection(update));
    } else {
      const note = doc.createElement("p");
      note.className = "note";
      note.textContent = "无可用更新。";
      nodes.push(note);
    }
    const guidance = doc.createElement("p");
    guidance.className = "read-only";
    guidance.textContent = GUIDANCE;
    nodes.push(guidance);
    return nodes;
  }

  // updateSection shows the target version and the package the application
  // applied. It is a reading: the window offers no update entry (APPSTORE-C-86).
  function updateSection(update) {
    const section = doc.createElement("section");
    section.className = "update";
    const heading = doc.createElement("h3");
    heading.textContent = "更新可用";
    section.append(heading);
    const list = doc.createElement("dl");
    const row = (label, value) => {
      const term = doc.createElement("dt");
      term.textContent = label;
      const description = doc.createElement("dd");
      description.append(value);
      list.append(term, description);
    };
    row("目标版本", text(update.version || "—"));
    row("目标摘要", text(update.digest || "—"));
    row("当前摘要", text(update.installedDigest || "—"));
    section.append(list);
    return section;
  }

  // conditionList renders the conditions the application object carries; the
  // window neither drops nor invents one (KOSD-C-33).
  function conditionList(conditions) {
    if (!Array.isArray(conditions) || conditions.length === 0) {
      return text("无");
    }
    const list = doc.createElement("ul");
    list.className = "conditions";
    for (const condition of conditions) {
      const item = doc.createElement("li");
      const parts = [`${condition.type}: ${condition.status}`];
      if (condition.reason) {
        parts.push(condition.reason);
      }
      if (condition.message) {
        parts.push(condition.message);
      }
      item.textContent = parts.join(" · ");
      list.append(item);
    }
    return list;
  }

  function renderDetail(entry) {
    const list = doc.createElement("dl");
    const row = (label, value) => {
      const term = doc.createElement("dt");
      term.textContent = label;
      const description = doc.createElement("dd");
      description.append(value);
      list.append(term, description);
    };

    row("显示名称", text(entry.name || entry.id));
    if (entry.description) {
      row("说明", text(entry.description));
    }
    row("标识", text(entry.id));
    row("版本", text(entry.version || "—"));
    row("来源", text(entry.source || "—"));
    row("包摘要", text(entry.digest || "—"));
    row("依赖", dependencyList(entry.dependencies));
    row("权限", permissionList(entry.permissions));
    row("安装参数", configList(entry.config));
    if (!entry.installable) {
      row("不可安装", text(entry.reason || "原因未知"));
      if (Array.isArray(entry.missing) && entry.missing.length > 0) {
        row("缺失能力", stringList(entry.missing));
      }
    }

    const nodes = [list];
    const note = doc.createElement("p");
    note.className = "note";
    note.textContent = "条目是安装来源；安装后才会产生应用。窗口不提供安装入口。";
    nodes.push(note);
    return nodes;
  }

  function text(value) {
    return doc.createTextNode(value);
  }

  function dependencyList(dependencies) {
    if (!Array.isArray(dependencies) || dependencies.length === 0) {
      return text("无");
    }
    const list = doc.createElement("ul");
    list.className = "fields";
    for (const dependency of dependencies) {
      const item = doc.createElement("li");
      const parts = [dependency.name];
      if (dependency.version) {
        parts.push(dependency.version);
      }
      if (dependency.scope === "cluster") {
        parts.push("集群级");
      }
      if (dependency.optional) {
        parts.push("可选");
      }
      item.textContent = parts.join(" · ");
      list.append(item);
    }
    return list;
  }

  // permissionList shows the capability names the entry's definition declares.
  // An empty array is the determined empty set, while a null set is a
  // declaration the control plane could not verify; the entry stays
  // uninstallable with its reason, so the two states never read alike
  // (APPSTORE-C-77, KOSD-C-73).
  function permissionList(permissions) {
    if (!Array.isArray(permissions)) {
      return text("无法验证权限");
    }
    if (permissions.length === 0) {
      return text("未声明权限");
    }
    const list = doc.createElement("ul");
    list.className = "permission-names";
    for (const permission of permissions) {
      const item = doc.createElement("li");
      item.textContent = permission;
      list.append(item);
    }
    return list;
  }

  // configList shows one field per declared structure entry. A sensitive field
  // is marked and carries no value or default: the surface reports only whether
  // it is set (KOSD-C-14, APPSTORE-C-28).
  function configList(fields) {
    if (!Array.isArray(fields) || fields.length === 0) {
      return text("无");
    }
    const list = doc.createElement("ul");
    list.className = "fields";
    for (const field of fields) {
      const item = doc.createElement("li");
      const parts = [field.name, field.type];
      if (field.required) {
        parts.push("必填");
      }
      if (field.sensitive) {
        parts.push("敏感（不回显）");
        if (field.description) {
          parts.push(field.description);
        }
        item.textContent = parts.join(" · ");
        list.append(item);
        continue;
      }
      if (field.default !== undefined && field.default !== null) {
        parts.push(`默认 ${field.default}`);
      }
      if (field.minimum !== undefined && field.minimum !== null) {
        parts.push(`最小 ${field.minimum}`);
      }
      if (field.maximum !== undefined && field.maximum !== null) {
        parts.push(`最大 ${field.maximum}`);
      }
      if (Array.isArray(field.enum) && field.enum.length > 0) {
        parts.push(`可选值 ${field.enum.join("/")}`);
      }
      if (field.description) {
        parts.push(field.description);
      }
      item.textContent = parts.filter((part) => part !== "" && part !== undefined && part !== null).join(" · ");
      list.append(item);
    }
    return list;
  }

  function stringList(values) {
    const list = doc.createElement("ul");
    list.className = "fields";
    for (const value of values) {
      const item = doc.createElement("li");
      item.textContent = value;
      list.append(item);
    }
    return list;
  }

  function setStatus(message, isBlocked = false) {
    elements.status.textContent = message;
    elements.status.classList.toggle("blocked", isBlocked);
  }

  return { start };
}

// addressSearch reads the query of one frame address; an address that does not
// parse names no console.
function addressSearch(href) {
  try {
    return new URL(href).searchParams;
  } catch {
    return null;
  }
}

// originOf returns the origin of one absolute address, or "" when the value is
// not one; the handshake compares whole origins, never path prefixes.
function originOf(value) {
  try {
    const parsed = new URL(value);
    return parsed.origin === "null" ? "" : parsed.origin;
  } catch {
    return "";
  }
}

if (typeof window !== "undefined" && typeof document !== "undefined") {
  createAppCenter({ document, window }).start();
}
