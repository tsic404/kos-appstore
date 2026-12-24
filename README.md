# kos-appstore

KOS 系统应用：应用中心。它把可浏览的应用目录与程序管理入口装进桌面：目录条目来自随包定义，写入由控制面执行。控制台会话页面承接安装、升级、回滚与卸载（`APPSTORE-C-84`）；iframe 应用窗口按 `APPSTORE-C-86` 只读，只展示应用令牌获准读取的目录与实例投影，并提示在控制台页面进行程序管理。以独立扩展包装载，不随控制面编译。

面向已安装 KOS 桌面的使用者。包格式由 `kos-sdk` 固定，第一方与第三方走同一条打包路径。

设计依据：`tsic/kos-design` 的 `kos-appstore/`（内部资料，需授权访问；本页的上手步骤不依赖它）。

## 前置

- 可用的 KOS 控制面与桌面（`kos-dashboard`），会话可读写控制面 API。
- 桌面宿主已接线安装动作；未接线时页面不会给出可提交的安装入口。
- 控制面节点的 `/var/lib/kosd/packages` 可用：安装从该目录读取包；本页在安装步骤投递本次归档。
- 有 Owner 或具备安装权限的会话。
- 构建需要 Go 1.27 与 Node 22+。
- 打包投递与清理只用于隔离、干净、可复位的试用环境；包目录或系统组件已有同名制品时停止，不覆盖；清理只处理本次创建的测试资源。

## 最短使用

```sh
make package
```

预期输出（摘要与归档，本版实测值）：

```text
sha256:dfa917611f0519bad3feb3558f913e331ce47129a2a18cf4963cce1a83790f5e dist/kos-appstore-1.0.0.tar.gz
```

合入 `main` 或推送 `v*` 标签后，CI 的 `publish` 作业把同一包与 `.digest` 发布到 `ghcr.io/tsic404/kos-appstore`（标签 `main`、`sha-<提交短码>` 或标签名），可用 `oras pull ghcr.io/tsic404/kos-appstore:<tag>` 取回。

在隔离环境先确认包目录与系统组件没有同名制品；存在时停止，不要覆盖。然后把归档放进控制面节点的包目录，再按打印的摘要创建系统组件：

```yaml
apiVersion: kos.tsic.top/v1beta1
kind: SystemComponent
metadata:
  name: kos-appstore
spec:
  package:
    reference: kos-appstore-1.0.0.tar.gz
    digest: sha256:dfa917611f0519bad3feb3558f913e331ce47129a2a18cf4963cce1a83790f5e
```

组件 `phase: Ready` 且 `PackageVerified=True` 后，从桌面打开「应用中心」。它有两个入口：

- **控制台会话页面**承接程序管理：宽窗为两行，上行为「可安装条目」（左）与「条目详情」（右），下行为「程序管理」（左）与「程序详情」（右）；窄窗改为单列。可安装条目列出随包的五个样本条目：`memcached` 1.6.0、`nginx` 1.27.0、`node-exporter` 1.8.0、`redis` 7.4.0、`whoami` 1.10.0，每个带版本、依赖、参数结构、包摘要与权限集合。选择条目在「条目详情」查看并进入安装向导；确认页取自控制面的计划请求，敏感参数只显示是否已设置。已安装实例的更新、回滚与卸载及其预检、取消、结果读回和变更记录都在此页面执行。
- **iframe 应用窗口**只读：读取同一页面投影的条目与实例，逐行显示当前/上一成功版本与更新目标，不显示安装、升级、回滚、卸载、确认/取消、变更记录或快捷方式控件，也不显示可点击的控制台页面跳转；每个实例旁只显示固定引导「窗口仅供查看；请在控制台页面进行程序管理」。程序管理无可见实例时显示「暂无已安装程序」，发现页无可见条目时显示「暂无可见目录条目」。

随包定义的摘要不匹配会使整个目录来源生成和打包中止，不会产出只缺一个条目的新包；已存在的不可安装条目仍显示，并始终给出原因。只有条目携带缺失能力清单（`entry.missing` 非空）时才额外列出缺失能力；两种情况都不给安装入口。完整安装、卸载与排查见 [usage/install.md](usage/install.md)。

## 边界

- 不托管包仓库，不自造分发协议，不绕过摘要校验（`KOSD-NG-3`）。
- 不拥有应用生命周期、卷与入口；安装、升级、回滚与卸载由控制面执行，状态与变更记录从控制面读取。
- 不提供平台与组件的升级入口；那部分归 `kos-updater`。
- 权限的确认与撤销归框架（`KOSD-C-75`）；本项目只展示声明，不提供授予或撤销入口。
- 目录条目不是已安装应用：条目列表不呈现刚安装的状态；窗口的实例读数来自「程序管理」分栏，写操作只在控制台会话页面。

## 验证状态

- 受测基线：k3d + k3s v1.31.5；控制面 `kosd@66dcbc85`，安装 `kosadm@597cdca`；运行观察的扩展包来自基线 `06c677ef15c953b2b7c163c0cd592cacc8319537`；当前 head 的改动未在该基线运行中复验。
- 当前 head 打包：`make package` → `sha256:dfa917611f0519bad3feb3558f913e331ce47129a2a18cf4963cce1a83790f5e`，与基线内容同摘要。
- 已实测（基线运行）：组件 `Ready`；`GET /api/v1/pages/app-center` 返回五个条目、参数结构与 `installable=true`（控制面页面投影，不是桌面渲染）。
- 未验证：桌面渲染与真实安装向导提交。缺失前置：可拉取样本镜像的集群与桌面会话。

## 文档

- 安装、卸载与排查：[usage/install.md](usage/install.md)
- 页面、目录来源、安装向导与模块职责：[reference.md](reference.md)
- 验收判据与用例归属：[verification/criteria.md](verification/criteria.md)
- 用户终点与证据形式：[verification/uat.md](verification/uat.md)
- 构建、测试与覆盖率：[development.md](development.md)

## 兼容旧入口

旧首页标题保留为跳转锚；内容已迁到右侧权威正文。

| 旧锚 | 新落点 |
|---|---|
| <a id="模块"></a>模块 | [reference.md#模块](reference.md#模块) |
| <a id="目录来源"></a>目录来源 | [reference.md#目录来源](reference.md#目录来源) |
| <a id="应用中心"></a>应用中心 | [reference.md#页面与窗口应用](reference.md#页面与窗口应用) |
| <a id="打包"></a>打包 | [reference.md#打包](reference.md#打包) |
| <a id="构建与测试"></a>构建与测试 | [development.md#命令](development.md#命令) |
