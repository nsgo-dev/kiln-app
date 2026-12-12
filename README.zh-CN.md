<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/banner/zh-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset=".github/banner/zh-light.webp">
    <img alt="Kiln" src=".github/banner/zh-light.webp" width="100%">
  </picture>
</p>

<p align="center">
  <a href="README.md">English</a> |
  <strong>简体中文</strong>
</p>

<p align="center">
  <a href="LICENSE"><img alt="许可证" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
</p>

<p align="center">
  面向 agent 的无头 3D 建模、渲染与动画工具，基于 <a href="https://github.com/nsgo-dev/nsgo-game">NSGo Game</a>。
</p>

<p align="center">
  <img src="docs/images/pelican.gif" alt="kiln 渲染的骑自行车的鹈鹕">
</p>

agent 用 NSGo Game 场景文件描述场景，用时间线过场动画描述运动。Kiln 在 CPU 上无需窗口和 GPU 即可渲染静帧、GIF 或 MP4，并输出带文件、行号与修复建议的诊断信息，让 agent 能在闭环中持续迭代。

## 特性

- **无头 CPU 渲染**：支持 MSAA、FXAA、HDR/OpenEXR 多通道 AOV、多种着色与叠加、全景、运动模糊，支持通过多核 `-fast` 瓦片光栅化快速预览 200k–1M 三角形高模，以及带降噪的离线 CPU 路径追踪（按光栅化器的材质（含光泽层 sheen 与次表面散射）、贴图、透明度、面光源和动画姿态着色，遇到画不出的各向异性和景深会给出警告）。渲染命令默认 `-device auto`，有 GPU 时用本机 GPU 渲染；产出游戏资源的 `sprite` 和 `batch` 默认使用逐位一致的 `-device cpu`。
- **精确定位诊断**：在渲染前捕获单位错误、零件悬空、IK 越界、循环断口和游戏资产预算超限。
- **声明式 SDF 雕刻**：从 `*.sculpt.yaml` 提取水密有机或硬表面网格，支持平滑融合、锐利折痕、表面细节层、贴图烘焙、自动蒙皮，以及写成具名变形目标的形态键。
- **参考图对比与拟合**：对照 `*.reference.yaml` 或直接 `-ref-front`/`-ref-side` 参考图衡量场景、雕刻、CAD 模型、混合装配及 `.glb`/`.obj`/`.stl` 资产的正交轮廓，并通过确定性有界搜索拟合雕刻或 CAD 参数；对雕刻可由轮廓不一致的区域推导需要调整的数值（`compare -suggest`、`fit -auto`）。
- **完整资产管线**：支持项目脚手架、光照贴图、高模到低模 PBR 贴图与精灵表烘焙、由预设或 `*.texture.yaml` 图层栈合成可平铺的程序化 PBR 纹理、雕刻与 CAD 混合装配、网格修改器与 LOD 链、人形与四足网格自动绑定骨骼并预览蒙皮权重、为人形骨架生成脚跟到脚尖滚动贴地的行走、奔跑与待机片段，以及带游戏事件的攻击与跳跃片段，镜像、倒放、变速与循环片段，在骨架间重定向人形片段与 BVH 动作捕捉、材质球预览，导入 `.glb`/`.obj`/`.stl`，并导出这些格式，或用于打印的 `.3mf` 与用于 CAD 的 `.step` 装配体，其 B-rep 实体带精确的圆柱、圆锥、球面与圆环面。
- **2D 场景与游戏精灵**：渲染 NSGo Game 2D 场景（精灵图层、瓦片地图、2D 相机与时间线），诊断精确到行；把 3D 资产烘焙为紧凑取景的精灵表，附 NSGo Game 可直接加载的 TexturePacker 图集：多段动画、镜像方向、每帧挂点与碰撞框，或把多个道具打进同一图集，可选裁剪装箱的像素风（调色板、抖动、描边），并行渲染各格。
- **免费素材库**：在 Poly Haven、ambientCG、Sketchfab、Poly Pizza、史密森尼学会、NASA、Objaverse 和 Gazebo Fuel 中搜索 CC0、CC-BY 与公有领域的模型、材质和 HDRI，下载时一并记录许可证、署名与文件哈希，可直接导入、指定为材质或用作天空。
- **可嵌入 Go 库与 NSGo 组件**：通过 `pkg/kiln` 在 Go 应用中检查源文件、读取格式说明、以可取消且带磁盘缓存和草稿精度的方式从磁盘或 `fs.FS` 构建资产并渲染 `*image.RGBA`，或通过 `pkg/modelview` 在 NSGo 界面中直接嵌入透明合成的交互式 3D 模型。

## 安装

Kiln 需要 `apps/kiln/go.mod` 中声明的 Go 版本。在克隆仓库后运行：

```sh
cd apps/kiln
go install ./cmd/kiln
```

`kiln preview` 在 `kiln-preview` 中显示模型与场景。它是基于 NSGo 的桌面查看器，需要显示器。在同一个克隆中把它安装到 `kiln` 旁边：

```sh
cd apps/preview
go install ./cmd/kiln-preview
```

## 使用

在 `apps/kiln` 目录下运行鹈鹕示例：

```sh
kiln check   examples/pelican/pelican.scene.yaml -anim examples/pelican/pelican.cutscene.yaml -loop
kiln inspect examples/pelican/pelican.scene.yaml -anim examples/pelican/pelican.cutscene.yaml -loop -track ankle_r,pedal_r_foot -json
kiln render  examples/pelican/pelican.scene.yaml -anim examples/pelican/pelican.cutscene.yaml -loop -frame 7 -size 480x270
kiln frames  examples/pelican/pelican.scene.yaml -anim examples/pelican/pelican.cutscene.yaml -loop -size 480x270 -ss 2 -gif
```

除 `mcp`、`schema` 和 `spec` 外每个命令都支持 `-json`，并在 stdout 输出恰好一个 JSON 文档（失败时亦然）。运行 `kiln help <命令>` 或查看[命令参考](docs/cli-reference.md)获取完整参数。

| 命令 | 用途 |
| --- | --- |
| `init` | 生成 `character`、`prop`、`scene` 或 `sculpt` 起手项目。 |
| `check` | 校验场景、动画、游戏资产预算、间隙、壁厚以及 FDM、SLA 或 SLS 的 3D 打印可行性；有错误时退出码为 1。 |
| `inspect` | 以 JSON 输出场景、雕刻件、CAD 模型、组装件与导入模型的统计、包围盒、连通组、拾取、间隙、接触、截面、壁厚、打印可行性、蒙皮、拓扑审计和识别出的几何特征（平面、孔、凸台、对称面、亏格）。 |
| `render`、`frames` | 渲染场景或模型文件的静帧，或帧序列，支持 AOV、叠加层、路径追踪、GIF 与 MP4。 |
| `views`、`turntable`、`sprite` | 渲染多视角拼图、360° 环绕转盘或带 JSON 图集的多方向精灵表。 |
| `material`、`texture`、`batch`、`bake`、`bakemaps`、`project` | 预览独立或程序化材质球、由预设或图层栈合成程序化 PBR 贴图、运行 YAML 渲染队列、烘焙光照贴图与探针、烘焙高模到低模 PBR 贴图，或把概念图投射烘焙到模型的 UV 图集上。 |
| `assets` | 搜索免费模型、材质与 HDRI 素材库，下载素材并记录其许可证与署名，管理部分素材库所需的 API 密钥。 |
| `gen`、`character` | 通过 OpenAI 兼容的图像 API 生成概念图与角色多视图，通过腾讯混元 3D 生成 3D 模型，或把 `*.character.yaml` 从多视图一路做到模型、场景与转台动画。 |
| `import`、`mesh`、`export` | 导入模型、运行网格与 LOD 修改器，或导出 `.glb`、`.obj`、`.stl`、`.3mf` 与 `.step`。 |
| `sculpt`、`cad`、`assemble` | 构建有机 `*.sculpt.yaml` 网格、参数化 `*.cad.yaml` 硬表面零件，或混合 `*.assembly.yaml` 资产。 |
| `draw` | 输出带尺寸标注的 SVG 工程图：第三角投影视图、虚线隐藏线、孔与凸台标注和标题栏。 |
| `uv`、`scopes`、`diff` | 审计 UV 布局、分析曝光与直方图，或逐像素对比两张 PNG。 |
| `reference`、`compare`、`fit` | 将概念图或三视图转换为参考遮罩与 `*.reference.yaml`，对照它或直接 `-ref-*` 图片衡量轮廓偏差，并拟合雕刻或 CAD 参数。 |
| `preview` | 在 `kiln-preview` 桌面窗口中显示模型或场景，复用已打开的窗口。 |
| `mcp` | 通过 stdio 把 `check`、`inspect`、`build`、`render`、`views` 和 `compare` 作为 MCP 工具提供。 |
| `spec`、`schema` | 输出 kiln 的 `cad`、`sculpt`、`assembly`、`reference`、`texture`、`character` 文件或 NSGo Game 的 `scene`、`material`、`animation`、`cutscene` 文件的精简语言参考或 JSON Schema。 |

`check` 和 `inspect` 用时远不到一秒。渲染耗时同时取决于三角形数和像素数，频繁渲染高面数雕刻件前建议先设置 `triangles` 预算。使用 `-device cpu` 时，同一 `GOARCH` 下输出像素完全一致，`manifest.json` 会记录架构与每帧哈希。

想让人查看 Agent 刚写好的资产时，`kiln preview` 会在 `kiln-preview` 窗口中打开它；若窗口已打开，则切换到该资产并把窗口提到最前。资产文件一有改动，窗口就会重新加载。`-new-window` 则另开一个窗口。

```sh
kiln preview examples/pelican/pelican.scene.yaml -anim examples/pelican/pelican.cutscene.yaml
```

没有 shell 的智能体可把 `kiln mcp` 加进客户端的 MCP 配置；它只提供编写、查看和与参考图比对的循环，其余命令只在 CLI 中提供。每个工具接受文件路径 `path` 或内联 YAML `text`，以 `dir` 作为解析相对路径的工作目录，命令的其他参数放在 `args` 中，返回该命令的 `-json` 文档；`render`、`views` 和 `compare` 还能直接返回 PNG 图像，`build` 能返回预览图，`views` 和 `compare` 只接受 `path` 不接受 `text`。各格式的 `kiln spec` 与 `kiln schema` 以资源 `kiln://spec/<format>` 和 `kiln://schema/<format>` 提供。

```json
{
  "mcpServers": {
    "kiln": { "command": "kiln", "args": ["mcp"] }
  }
}
```

## Go 库

外部 Go 应用可直接导入 `github.com/nsgo-dev/kiln-app/apps/kiln/pkg/kiln` 嵌入无头渲染器：

```go
sc, ds, err := kiln.LoadModel("model.glb", kiln.ModelOptions{NormalizeSize: 2.0, StudioLighting: true})
// Or load a scene from disk / fs.FS:
// sc, ds, err := kiln.LoadScene("scene.yaml", kiln.SceneOptions{BakeProbes: true})
// cs, cds, err := kiln.LoadCutscene("clip.cutscene.yaml", sc, kiln.CutsceneOptions{FPS: 24, Loop: true})

sess, err := kiln.NewSession(sc, kiln.SessionOptions{
    Width:       640,
    Height:      360,
    Transparent: true, // alpha-premultiplied *image.RGBA with alpha-0 background
    MSAA:        4,
})
defer sess.Close()

bounds, _, _ := sc.Bounds("")
cam := kiln.OrbitCamera(bounds, 35, 20, 0, 40, 640.0/360.0)
img, stats, err := sess.Render(cam)
```

`pkg/kiln` 不读写 `os.Stdout`/`os.Stderr`，也不调用 `os.Exit`，返回结构化的 `[]kiln.Diagnostic`，并在反复或乱序调用 `Cutscene.Seek(t)` 时保持姿态确定。可通过 `kiln.Check`/`CheckFS`、`kiln.Spec`/`Specs`/`Schema` 以及支持 `context.Context`、`QualityDraft`、依赖追踪与可选限额 `CacheDir` 的 `kiln.Build`/`BuildFS` 在进程内复用与 CLI 相同的创作闭环。会话默认使用 `kiln.DeviceAuto`：机器有 GPU 且程序用 `import _ "github.com/nsgo-dev/kiln-app/apps/kiln/pkg/kiln/gpu"` 链接了 GPU 后端（NSGo 应用已自带）时在 GPU 上渲染，否则在 CPU 上渲染；需要逐位一致的像素时设置 `Device: kiln.DeviceCPU`。对于 NSGo 界面应用，`github.com/nsgo-dev/kiln-app/apps/kiln/pkg/modelview` 提供透明合成的 3D 模型组件，静止时仅展示静态图不占 GPU 表面，旋转或拖动时无缝切入实时渲染，支持后台草稿到完整构建、无硬件 GPU 时的后台渲染与无窗口 `RenderStill`（见 `apps/kiln/examples/modelview`）。链接了 Kiln 的程序可通过 `github.com/nsgo-dev/kiln-app/apps/kiln/pkg/kilncli` 直接充当 `kiln` 命令，无需附带可执行文件：在 `main` 第一行调用 `kilncli.Dispatch()`，程序以 `kiln` 之名启动时即运行命令行；`kilncli.Link(dir)` 在一个专属于它的目录中为它维护一个 `kiln` 入口，供加入其智能体的 `PATH`；`kilncli.Run` 在进程内运行单条命令；`kilncli.Skill()`（即 `kiln skill` 的输出）是讲解整套流程的智能体技能。GPU 后端由程序自行链接。

## 文档

- [为 kiln 编写场景](docs/authoring.md)：场景规范、雕刻与参考图格式、动画、确定性与全部诊断代码。
- [命令参考](docs/cli-reference.md)：自动生成的全部命令与参数说明。
- [免费 3D 素材](docs/assets.md)：搜索、下载和使用素材库中的素材，以及它们的许可证与 API 密钥。
- [生成式资产](docs/generate.md)：由生成式服务产出的概念图、多视图与 3D 模型，以及它们的费用、缓存与来源记录。
- [鹈鹕示例](apps/kiln/examples/pelican/README.md)：演示场景搭建说明。
- [Hop 示例](apps/kiln/examples/hop/README.md)：带精灵图集与时间线过场动画的小型 2D 场景。
- [架构](ARCHITECTURE.md)：代码地图、边界、核心流程与设计主题。
- [Agent 指南](AGENTS.md)：仓库规范与验证流程。

## 开发

命令行与 Go 库位于 `apps/kiln`，桌面查看器位于独立模块 `apps/preview`，同样的命令在两处都适用：

```sh
cd apps/kiln
go vet ./...
go test ./...
```

修改命令或参数后，用 `go test ./internal/cli -run TestReference -update` 重新生成[命令参考](docs/cli-reference.md)。改动代码前请先阅读 [ARCHITECTURE.md](ARCHITECTURE.md) 与 [AGENTS.md](AGENTS.md)。

## 许可证

基于 [Apache-2.0 许可证](LICENSE) 开源。
