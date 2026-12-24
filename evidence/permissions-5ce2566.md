# App-center window permissions: browser evidence

- head: `5ce2566d69bff283d975a2f7b59f97c2c1581759`
- design anchor: `tsic/kos-design@3b7608e5c1c174cd2ecfa765ab985cc3f6565664` (APPSTORE-C-77)
- page: shipped `assets/index.html`, `app.js`, `app.css` from this head, embedded in a same-origin console frame
- control plane: local stand-in answering `GET /api/v1/pages/app-center`; not a real cluster
- viewports: 1440x900 (window 1120x720) and 390x844
- run: `permissions-5ce2566-run-report.json`

## Observed

1. Declared set (`permissions: ["notifications"]`): the detail 权限 row shows `notifications` (one item), the entry stays installable and no 不可安装 row appears. `permissions-5ce2566-01-declared-1440x900.png`.
2. Empty declared set (`permissions: []`): the detail 权限 row shows `未声明权限`; the entry stays installable and no 不可安装 row appears. `permissions-5ce2566-02-undeclared-1440x900.png`.
3. Unverifiable set (`permissions: null`, entry uninstallable): the detail 权限 row shows `无法验证权限` and never `未声明权限`; the detail 不可安装 row keeps the control plane's reason `包内容与摘要不一致或定义不合法：permission "notifications" is declared twice`, and the entry list also shows `不可安装：…`. Detail renders no button or install control. `permissions-5ce2566-03-unverifiable-1440x900.png`.
4. 390x844: the unverifiable detail keeps `无法验证权限` and the uninstallable reason with no horizontal overflow. `permissions-5ce2566-04-unverifiable-390x844.png`.
5. Console: 0 errors, 0 warnings, 0 uncaught exceptions.
6. Network: one `GET /api/v1/pages/app-center` per load with the window token, plus static assets; no POST/PUT/DELETE, no 4xx/5xx and no failed requests.
