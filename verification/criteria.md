# 验收判据与用例归属

本页记录应用中心的可观察验收判据和用例落点；执行记录与证据留在对应 PR/任务，不写进本页。

## 判据

| 判据 | 可观察结果 | 用例落点 |
|---|---|---|
| 目录条目可见 | 组件 `Ready` 后，`GET /api/v1/pages/app-center` 的 `entries` 项列出随包五个条目的标识、版本、依赖、参数结构与包摘要。 | `tests/unit/entries.test.js`、`tests/integration/catalogue-sync` |
| 安装入口归属 | 条目的安装动作是控制面 `POST /api/v1/resources/Application`；页面本身不持有集群凭据。 | `tests/unit/install-flow.test.js`、`tests/integration/install-flow` |
| 随包定义摘要错误 | `catalogue` 的 `load` 返回错误，`Source` 与 `Manifest` 随之中止：整个目录来源生成和打包失败，不会产出只缺一个条目的目录或包。 | 实现约束：`catalogue/catalogue.go` 的 `load`/`Source`、`declaration/declaration.go` 的 `Manifest`；当前无独立负例单测，用 UAT-APPS-3A 的打包失败输出作证据。 |
| 已有条目不可安装 | 已加载条目仍可见，始终显示控制面给出的原因；只有 `entry.missing` 非空时才额外列出缺失能力，没有安装入口。 | `tests/unit/install-flow.test.js`、`tests/integration/install-refusal` |
| 参数结构生成表单 | 字段类型、默认值、必填、范围与枚举来自配置结构，不硬编码应用字段；越界或枚举不符由写路径拒绝。 | `tests/unit/install-form.test.js`、`tests/integration/container-arguments` |
| 敏感参数只写 | 敏感字段只显示是否已设置，不回显值；确认预览只列非敏感值。 | `tests/unit/sensitive-parameters.test.js`、`tests/integration/sensitive-parameter` |
| 确认预览 | 确认页取控制面的计划请求结果，按字段名列出本次提交的非敏感配置值；不通过计划请求不提交。 | `tests/unit/install-confirmation.test.js`、`tests/integration/install-confirmation`、`tests/integration/upgrade-preview` |
| 权限展示 | 详情与确认列出同一份包声明权限；未声明的权限名不出现，也没有授予或撤销入口。 | `tests/unit/permissions.test.js`、`tests/integration/permission-display` |
| 升级入口 | 升级项给出 `Available` / `SourceMissing`，动作是控制面写请求；来源缺失时不给升级路径。 | `tests/unit/upgrade-*.test.js`、`tests/integration/upgrade-*` |
| 安装后可见性 | 条目本身不是应用；安装完成后应用从「已安装应用」读取，不从条目推断。 | `tests/unit/visibility.test.js`、`tests/integration/application-visibility` |

## 用例边界

- `tests/unit/` 是单测与覆盖率的唯一来源：加载 `assets/app.js` 的窗口模块，用 `harness.js` 的假文档、假窗口、假 fetch、假时钟驱动；不启动控制面、不访问网络。
- `tests/integration/` 只用 envtest 启动真实 kube-apiserver 与 etcd，经控制面 API 与目录同步观察外部行为；它不计入覆盖率，也不替代桌面或真实安装环境。
- 页面断言取控制面页面读取的返回值；它证明页面数据面，不等于浏览器渲染。
