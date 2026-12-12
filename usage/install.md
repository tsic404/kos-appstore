# 安装、卸载与排查

本页给出把应用中心装进 KOS 的完整步骤。最短示例见 [../README.md](../README.md)。

## 前置

- 控制面已安装并可达；桌面（`kos-dashboard`）已装载。
- 桌面宿主已接线安装动作；未接线时页面不会给出可提交的安装入口。
- 控制面节点的 `/var/lib/kosd/packages` 是安装读取包的目录。扩展包必须出现在该目录，`SystemComponent.spec.package.reference` 写目录内的文件名，不是 URL。
- 安装会话是 Owner 或具备系统组件写权限的账号。
- 构建机有 Go 1.27 与 Node 22+；`make package` 不访问网络。
- 打包投递、安装与清理只用于隔离、干净、可复位的试用环境；包目录或系统组件已有同名制品时停止，不覆盖、不清理既有资源。

## 打包

```sh
make package
```

命令写出两个文件：

- `dist/kos-appstore-1.0.0.tar.gz`：安装请求引用的归档。
- `dist/kos-appstore-1.0.0.digest`：与归档内容一致的 `sha256:` 摘要。

同一源码与同一输入产出同一字节，所以摘要可复算。归档结构固定为 `manifest.json`、`assets/<path>` 与 `digest`；摘要覆盖清单与全部 UI 资产。

## 安装

1. 先确认包目录与系统组件没有同名制品；存在时停止，不要覆盖：

   ```sh
   test ! -e /var/lib/kosd/packages/kos-appstore-1.0.0.tar.gz
   ```

   确认后把归档复制到控制面节点的包目录：

   ```sh
   install -m 0644 dist/kos-appstore-1.0.0.tar.gz /var/lib/kosd/packages/
   ```

   容器内运行的控制面需要该目录已映射进节点；未映射时安装会在包读取阶段失败，而不是在页面上给出原因。

2. 创建系统组件，`reference` 用文件名，`digest` 用打包打印或 `.digest` 文件里的值：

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

3. 等组件就绪。四个条件都应为 `True`：

   - `PackageVerified`：摘要与清单校验通过。
   - `DependenciesMet`：声明的依赖已满足（本包没有组件依赖）。
   - `ContributionsLoaded`：目录来源、页面与窗口应用已装载。
   - `Reconciled`：控制面已完成本轮调和。

   `phase: Ready` 与 `health.state: Healthy` 是用户可见的最终状态。

4. 从桌面打开「应用中心」。页面出现在桌面应用列表后，随包目录条目即可读取。

## 卸载

删除本次测试创建的系统组件即可；若组件在本示例之前已存在，不要用它充当测试对象或清理对象。应用中心没有需要保留的对象类；已安装的应用属于控制面，不随本组件卸载而删除。卸载后页面与窗口应用撤下，已安装应用继续存在。

## 排查

| 现象 | 检查 |
|---|---|
| `PackageVerified=False` | `reference` 是否是包目录内的文件名；`digest` 是否与归档一致；归档是否被移动或改写。 |
| `ContributionsLoaded=False` | 控制面是否支持该扩展的框架版本（本包 `>=1.0`）；声明是否被包校验拒绝。 |
| 页面不出现 | 组件是否 `Ready`；桌面是否已装载；包目录是否真的映射进了控制面所在节点。 |
| 条目不存在或目录为空 | 随包定义的摘要与文件内容不一致时，加载阶段即拒绝，整个目录来源生成和打包中止；不会只缺一个条目。检查 `catalogue/definitions/` 的包摘要与归档内容。 |
| 条目存在但不可安装 | 控制面目录给出的原因会显示；只有条目携带 `entry.missing` 时才额外列出缺失能力。修复来源后重新同步。 |
| 安装向导提交被拒 | 缺失必填、越界或枚举不符会在界面指出字段与约束；确认预览来自控制面的计划请求，不通过就修正输入。 |
