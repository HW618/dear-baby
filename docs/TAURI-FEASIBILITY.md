# 「亲亲宝贝（Qinqin Baby）」Rust + Tauri 技术可行性评估报告

> **评估对象**：Tauri v2 Mobile（Web 前端 + Rust 移动壳 / 系统 WebView 渲染）  
> **对照基准**：[PRD.md](file:///home/jp3-wchajl/.t3/projects/dear-baby/docs/PRD.md)（v2.1）及已评估的 [FLUTTER-GO-FEASIBILITY.md](file:///home/jp3-wchajl/.t3/projects/dear-baby/docs/FLUTTER-GO-FEASIBILITY.md)

---

## 1. 总体结论

**可行性评级：理论上可行，但工程性价比低，不推荐用于本项目（强烈建议坚持 Flutter + Go）。**

Tauri（特指支持 iOS/Android 的 **Tauri v2**）的核心定位是**“桌面端优先（macOS / Windows / Linux），兼顾移动端”**。而「亲亲宝贝」是一个**纯移动端高频交互、面向抱娃单手与长辈旧安卓机场景**的应用，把 Tauri Mobile 用在这里属于技术错配，会带来较高的原生桥接与 WebView 兼容成本。

---

## 2. 技术架构与优劣势拆解

Tauri v2 的运行机制是：**Web 前端（HTML/CSS/JS）跑在系统原生 WebView（iOS `WKWebView` / Android System WebView）中，通过 IPC 调用本地 Rust 代码及 Swift/Kotlin 原生插件。**

### 2.1 潜在优势
1. **Web 生态与轻量化体积**：前端可用熟悉的 Vue/React 编写，且复用系统 WebView 无需打包独立渲染引擎，安装包体积较小。
2. **Rust 本地核心安全高效**：本地 SQLite 加密存储、数据校验由 Rust 承担，内存安全且性能高。
3. **后期做网页版（H5）无缝**：Web UI 本身就是网页技术，如果未来需要独立 H5 版几乎零改造成本。

### 2.2 针对「亲亲宝贝」的四大核心短板（劝退点）

| 风险维度 | 具体表现与对 PRD 落地的影响 |
| :--- | :--- |
| **1. 移动端生态与国产能力支持薄弱** | Tauri v2 移动端刚起步不久，社区插件远不如 Flutter 丰富。本项目 V1.0~M2 需要的 **App Links/Universal Links、保存高清长图到相册（Android Scoped Storage 适配）、国内推送厂商通道、V1.1 高品质录音采集、M2 扫码**，很多缺乏成熟开箱即用的 Tauri 插件，大概率需要自己用 **Rust + Swift + Kotlin** 手写原生插件桥接。 |
| **2. 长辈安卓旧机的 WebView 碎片化灾难** | 爷爷/奶奶/姥姥/姥爷使用的手机常见各品牌旧款安卓机，不同系统自带的 Android System WebView 版本差异极大。<br>本项目的核心体验——**底部输入框在软键盘弹起时精准吸顶、左滑删除与列表滚动防冲突、奶瓶手指高频跟手滑动、冷启动 1.5s 秒开**——在杂牌/旧版 WebView 上极易出现闪烁、掉帧和键盘遮挡 Bug，排查成本极高。 |
| **3. 技术栈链路过长（维护心智负担重）** | 若采用“Tauri Mobile + Go 服务端”，整个项目将同时包含 **Web 前端（TS） + Rust 端壳 + Swift/Kotlin 原生补丁 + Go 后端** 四层语言与构建体系。一个相册权限或输入法 Bug 可能需要跨 3~4 层调试；而 **Flutter + Go** 只有清晰的 **Dart + Go** 两层。 |
| **4. App Store WebView 审核敏感性** | Apple 对基于 WebView 呈现的应用审核（如 Guideline 4.2）往往更严格，若缺少原生导航栈转场与标准系统控件手感，容易因“类似网页封装”被反复问询或打回；Flutter 原生级路由与组件质感过审更稳。 |

---

## 3. Tauri Mobile vs Flutter 横向对比（针对本项目）

| 对比维度 | Rust + Tauri v2 Mobile | Flutter（iOS + Android） |
| :--- | :---: | :---: |
| **核心基因** | 桌面端优先，移动端补充 | **纯正移动端优先**（千万级消费者 App 验证） |
| **UI 渲染一致性（尤其旧安卓机）** | ⭐⭐（强依赖各手机内置 WebView 版本） | ⭐⭐⭐⭐⭐（自带渲染引擎，全机型像素级一致） |
| **奶瓶滑动 / 左滑删除 / 键盘避让** | ⭐⭐⭐（WebView 手势与软键盘适配坑多） | ⭐⭐⭐⭐⭐（原厂手势体系与键盘避让极稳） |
| **相册保存 / 录音 / 扫码 / 深度链接插件** | ⭐⭐（大量需自写 Swift/Kotlin 桥接） | ⭐⭐⭐⭐⭐（高星成熟插件开箱即用） |
| **工具链复杂度（配合 Go 后端）** | TS + Rust + Swift/Kotlin + Go（4套） | **Dart + Go（2套）** |
| **适合场景** | 需要优先做 Windows/macOS 桌面端，顺带出手机版 | **纯手机端高频工具、讲究极致丝滑手感与适老稳定** |

---

## 4. 总结建议

- **什么时候该用 Tauri？** 当你要做桌面端软件（如电脑端育儿管理后台、本地 AI 知识库、跨平台桌面效率工具）时，Tauri 是极佳选择。
- **「亲亲宝贝」该怎么选？** 维持上一轮确认的 **Flutter（iOS + Android）+ Go（服务端）** 路线是最理性的选择——研发路径最短、长辈手机兼容最稳、插件生态最全、后续微信小程序也能 100% 复用 Go 后端。
