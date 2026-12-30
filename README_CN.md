[中文版](README_CN.md) | [English Version](README.md)

# <img src="img/logo.svg" width="300">

这是一款用于创建通用图数据结构、对其进行修改、分析和可视化的库。

# 特性

* 支持任意类型的通用顶点，例如 `int` 或 `City`。
* 图的特征和相应的验证，例如在无环图中进行循环检查。
* 寻找路径或连通图的算法，例如最短路径或强连通图。
* 识别码的算法，包括贪心识别码、精确最小识别码和识别码验证。
* 转换和表示的算法，例如传递闭包或拓扑排序。
* 非递归图遍历的算法，例如 DFS 或 BFS。
* 顶点和边可以包含可选的元数据，例如权重或自定义属性。
* 使用 DOT 语言和 Graphviz 进行图形可视化。
* 通过使用自己的 `Store` 实现，可以集成任何存储后端。
* 包含广泛的测试，覆盖率约为 90%，且没有任何依赖项。

> 状态：由于 graph 版本处于 0.x 阶段，公共 API 不应被视为稳定的。
 
> README 可能包含未发布的更改。请查看 [latest documentation](https://pkg.go.dev/github.com/dominikbraun/graph).

# 入门指南

```
go get github.com/dominikbraun/graph
```

# 快速示例

## 创建整数类型节点ID图

![graph of integers](img/simple.svg)

```go
g := graph.New(graph.IntHash)

_ = g.AddVertex(1)
_ = g.AddVertex(2)
_ = g.AddVertex(3)
_ = g.AddVertex(4)
_ = g.AddVertex(5)

_ = g.AddEdge(1, 2)
_ = g.AddEdge(1, 4)
_ = g.AddEdge(2, 3)
_ = g.AddEdge(2, 4)
_ = g.AddEdge(2, 5)
_ = g.AddEdge(3, 5)
```

## 创建整数类型节点ID有向无环图

![directed acyclic graph](img/dag.svg)

```go
g := graph.New(graph.IntHash, graph.Directed(), graph.Acyclic())

_ = g.AddVertex(1)
_ = g.AddVertex(2)
_ = g.AddVertex(3)
_ = g.AddVertex(4)

_ = g.AddEdge(1, 2)
_ = g.AddEdge(1, 3)
_ = g.AddEdge(2, 3)
_ = g.AddEdge(2, 4)
_ = g.AddEdge(3, 4)
```

## 创建自定义类型节点ID图

要详细了解此示例，请参见 [concept of hashes](https://pkg.go.dev/github.com/dominikbraun/graph@v0.17.0-rc4#hdr-Hashes).

```go
type City struct {
    Name string
}

cityHash := func(c City) string {
    return c.Name
}

g := graph.New(cityHash)

_ = g.AddVertex(london)
```

## 创建边带权重的图

![weighted graph](img/cities.svg)

```go
g := graph.New(cityHash, graph.Weighted())

_ = g.AddVertex(london)
_ = g.AddVertex(munich)
_ = g.AddVertex(paris)
_ = g.AddVertex(madrid)

_ = g.AddEdge("london", "munich", graph.EdgeWeight(3))
_ = g.AddEdge("london", "paris", graph.EdgeWeight(2))
_ = g.AddEdge("london", "madrid", graph.EdgeWeight(5))
_ = g.AddEdge("munich", "madrid", graph.EdgeWeight(6))
_ = g.AddEdge("munich", "paris", graph.EdgeWeight(2))
_ = g.AddEdge("paris", "madrid", graph.EdgeWeight(4))
```

## 执行深度优先搜索

这个示例按 DFS 顺序遍历并打印图中的所有顶点。

![depth-first search](img/dfs.svg)

```go
g := graph.New(graph.IntHash, graph.Directed())

_ = g.AddVertex(1)
_ = g.AddVertex(2)
_ = g.AddVertex(3)
_ = g.AddVertex(4)

_ = g.AddEdge(1, 2)
_ = g.AddEdge(1, 3)
_ = g.AddEdge(3, 4)

_ = graph.DFS(g, 1, func(value int) bool {
    fmt.Println(value)
    return false
})
```

```
1 3 4 2
```

## 查找强联通分量

![strongly connected components](img/scc.svg)

```go
g := graph.New(graph.IntHash)

// Add vertices and edges ...

scc, _ := graph.StronglyConnectedComponents(g)

fmt.Println(scc)
```

```
[[1 2 5] [3 4 8] [6 7]]
```

## 查找最短路径

![shortest path algorithm](img/dijkstra.svg)

```go
g := graph.New(graph.StringHash, graph.Weighted())

// Add vertices and weighted edges ...

path, _ := graph.ShortestPath(g, "A", "B")

fmt.Println(path)
```

```
[A C E B]
```

## 查找生成树

![minimum spanning tree](img/mst.svg)

```go
g := graph.New(graph.StringHash, graph.Weighted())

// Add vertices and edges ...

mst, _ := graph.MinimumSpanningTree(g)
```

## 查找最小识别码

下面的无向图包含八个顶点和十二条边。

![生成的 8 顶点图](img/identifying-code-graph.svg)

```go
g := graph.New(graph.IntHash)

for vertex := 1; vertex <= 8; vertex++ {
    _ = g.AddVertex(vertex)
}

edges := [][2]int{
    {1, 2}, {1, 4}, {2, 3}, {2, 4},
    {2, 5}, {2, 7}, {2, 8}, {3, 7},
    {4, 6}, {4, 7}, {5, 7}, {6, 8},
}
for _, edge := range edges {
    _ = g.AddEdge(edge[0], edge[1])
}

code, err := graph.MinimumIdentifyingCode(g)
if err != nil {
    panic(err)
}
sort.Ints(code)

valid, err := graph.IsIdentifyingCode(g, code)
if err != nil {
    panic(err)
}

fmt.Println(code)
fmt.Println(valid)
```

一种可能的运行结果为：

```
[3 4 7 8]
true
```

一个图可能存在多个最小识别码。本示例生成了下面这个大小为四的识别码：

![最小识别码](img/minimum-identifying-code.svg)

## 执行拓扑排序

![topological sort](img/topological-sort.svg)

```go
g := graph.New(graph.IntHash, graph.Directed(), graph.PreventCycles())

// Add vertices and edges ...

// For a deterministic topological ordering, use StableTopologicalSort.
order, _ := graph.TopologicalSort(g)

fmt.Println(order)
```

```
[1 2 3 4 5]
```

## 执行传递闭包削减

![transitive reduction](img/transitive-reduction-before.svg)

```go
g := graph.New(graph.StringHash, graph.Directed(), graph.PreventCycles())

// Add vertices and edges ...

transitiveReduction, _ := graph.TransitiveReduction(g)
```

![transitive reduction](img/transitive-reduction-after.svg)

## 禁止创建环路

![cycle checks](img/cycles.svg)

```go
g := graph.New(graph.IntHash, graph.PreventCycles())

_ = g.AddVertex(1)
_ = g.AddVertex(2)
_ = g.AddVertex(3)

_ = g.AddEdge(1, 2)
_ = g.AddEdge(1, 3)

if err := g.AddEdge(2, 3); err != nil {
    panic(err)
}
```

```
panic: 在 2 和 3 之间创建的边将会引入一个环
```

## 使用 Graphviz 图可视化

以下示例将为 `g` 生成一个 DOT 描述，并将其写入给定的文件中。

```go
g := graph.New(graph.IntHash, graph.Directed())

_ = g.AddVertex(1)
_ = g.AddVertex(2)
_ = g.AddVertex(3)

_ = g.AddEdge(1, 2)
_ = g.AddEdge(1, 3)

file, _ := os.Create("./mygraph.gv")
_ = draw.DOT(g, file)
```

要使用 Graphviz 从创建的文件生成 SVG，请使用如下命令：

```
dot -Tsvg -O mygraph.gv
```

`DOT` 函数还支持渲染图属性：

```go
_ = draw.DOT(g, file, draw.GraphAttribute("label", "my-graph"))
```

### 按照此文档绘制图

![simple graph](img/simple.svg)

图使用以下程序进行渲染：

```go
package main

import (
	"os"

	"github.com/dominikbraun/graph"
	"github.com/dominikbraun/graph/draw"
)

func main() {
	g := graph.New(graph.IntHash)

	_ = g.AddVertex(1, graph.VertexAttribute("colorscheme", "blues3"), graph.VertexAttribute("style", "filled"), graph.VertexAttribute("color", "2"), graph.VertexAttribute("fillcolor", "1"))
	_ = g.AddVertex(2, graph.VertexAttribute("colorscheme", "greens3"), graph.VertexAttribute("style", "filled"), graph.VertexAttribute("color", "2"), graph.VertexAttribute("fillcolor", "1"))
	_ = g.AddVertex(3, graph.VertexAttribute("colorscheme", "purples3"), graph.VertexAttribute("style", "filled"), graph.VertexAttribute("color", "2"), graph.VertexAttribute("fillcolor", "1"))
	_ = g.AddVertex(4, graph.VertexAttribute("colorscheme", "ylorbr3"), graph.VertexAttribute("style", "filled"), graph.VertexAttribute("color", "2"), graph.VertexAttribute("fillcolor", "1"))
	_ = g.AddVertex(5, graph.VertexAttribute("colorscheme", "reds3"), graph.VertexAttribute("style", "filled"), graph.VertexAttribute("color", "2"), graph.VertexAttribute("fillcolor", "1"))

	_ = g.AddEdge(1, 2)
	_ = g.AddEdge(1, 4)
	_ = g.AddEdge(2, 3)
	_ = g.AddEdge(2, 4)
	_ = g.AddEdge(2, 5)
	_ = g.AddEdge(3, 5)

	file, _ := os.Create("./simple.gv")
	_ = draw.DOT(g, file)
}
```

使用 neato 引擎进行可视化：

```
dot -Tsvg -Kneato -O simple.gv
```

这个例子使用Graphviz支持的 [Brewer color scheme](https://graphviz.org/doc/info/colors.html#brewer)。

## 存储边属性

边可以具有一个或多个属性，用于存储元数据。在[visualizing a graph](#visualize-a-graph-using-graphviz) 时将考虑这些属性。
例如，此边将呈现为红色：

```go
_ = g.AddEdge(1, 2, graph.EdgeAttribute("color", "red"))
```

要获取所有支持的属性的概述，请查看
[DOT documentation](https://graphviz.org/doc/info/attrs.html).

The stored attributes can be retrieved by getting the edge and accessing the `Properties.Attributes`
field.
可以通过获取边并访问 `Properties.Attributes` 字段来检索存储的属性。

```go
edge, _ := g.Edge(1, 2)
color := edge.Properties.Attributes["color"] 
```

## 存储边数据

还可以在边上存储任意类型属性数据，而不仅仅是键值字符串对。此数据类型为 `any`。

```go
_  = g.AddEdge(1, 2, graph.EdgeData(myData))
```

可以通过获取边并访问 `Properties.Data` 字段来检索存储的数据。

```go
edge, _ := g.Edge(1, 2)
myData := edge.Properties.Data 
```

### 更新边数据

可以使用 `Graph.UpdateEdge` 更新边属性。以下示例向边 (A,B) 添加了一个新的 `color` 属性，并将边权重设置为 10。

```go
_ = g.UpdateEdge("A", "B", graph.EdgeAttribute("color", "red"), graph.EdgeWeight(10))
```

`Graph.UpdateEdge` 的方法签名和接受的函数选项与 `Graph.AddEdge` 完全相同。

## 存储点属性

顶点可能具有一个或多个属性，可用于存储元数据。在 [visualizing a graph](#visualize-a-graph-using-graphviz) 时将考虑这些属性。
例如，此顶点将以红色渲染：

```go
_ = g.AddVertex(1, graph.VertexAttribute("style", "filled"))
```

存储在顶点中的数据可以通过使用 `VertexWithProperties` 获取顶点，并访问 `Attributes` 字段来检索。

```go
vertex, properties, _ := g.VertexWithProperties(1)
style := properties.Attributes["style"]
```

要获取所有支持的属性的概述，请查看
[DOT documentation](https://graphviz.org/doc/info/attrs.html).

## 将图存储在自定义存储中

可以通过实现 `Store` 接口并使用它初始化一个新的图，来集成任何存储后端：

```go
g := graph.NewWithStore(graph.IntHash, myStore)
```

恰当实现 `Store` 接口，参考 [documentation](https://pkg.go.dev/github.com/dominikbraun/graph#Store)。
[`graph-sql`](https://github.com/dominikbraun/graph-sql) 是一个可直接使用的 SQL 存储实现。
# 文档

完整文档可在以下位置找到： [pkg.go.dev](https://pkg.go.dev/github.com/dominikbraun/graph).

## Agent 模式：对话、可视化、API 与存储

项目现在同时提供一个可直接启动的图 Agent。它仍然调用本项目原有的
`graph` 和 `draw` 包来创建图、验证识别码并生成 DOT；新增部分负责对话式
解析、约束生成、网页展示和工具编排。

在安装 Go 1.18 或更高版本后运行：

```powershell
go run ./agent/cmd/agent -addr :8080 -store agent-data/store.json
```

然后打开 <http://localhost:8080/>。网页包含对话框、图形 SVG 预览、DOT 文本、
识别码结果、文献搜索和存储器列表。存储器是 JSON 文件，可保存任意 JSON 内容，
因此命令、程序源码和生成的图都能通过同一套接口管理。

关键接口示例：

```powershell
# 对话式执行：返回并保存 5 个 8 顶点无三角形图
Invoke-RestMethod http://localhost:8080/api/chat -Method Post -ContentType 'application/json' -Body '{"message":"生成5个8个顶点且不包含三角形的一般图","seed":42}'

# 直接按 JSON 约束生成图
Invoke-RestMethod http://localhost:8080/api/graphs/generate -Method Post -ContentType 'application/json' -Body '{"vertices":8,"count":5,"triangle_free":true,"store":true,"seed":42}'

# 调用原项目识别码算法分析已有图
Invoke-RestMethod http://localhost:8080/api/graphs/analyze -Method Post -ContentType 'application/json' -Body '{"vertices":[1,2,3,4],"edges":[{"source":1,"target":2},{"source":2,"target":3},{"source":3,"target":4},{"source":4,"target":1}],"operation":"all"}'

# 保存任意命令、程序或 JSON 数据
Invoke-RestMethod http://localhost:8080/api/store -Method Post -ContentType 'application/json' -Body '{"kind":"program","name":"example.go","content":"package main"}'

# 搜索文献（默认离线参考文献，也支持在线适配器）
Invoke-RestMethod http://localhost:8080/api/search -Method Post -ContentType 'application/json' -Body '{"query":"identifying codes in graphs","limit":5}'
```

对话是有会话上下文的。把第一轮返回的 `session_id` 带到下一轮，就可以继续操作同一批图：

```powershell
$first = Invoke-RestMethod http://localhost:8080/api/chat -Method Post -ContentType 'application/json' -Body '{"message":"生成5个8个顶点且不包含三角形的一般图","seed":42}'
$followup = Invoke-RestMethod http://localhost:8080/api/chat -Method Post -ContentType 'application/json' -Body (@{message='高亮图1和图2的识别码';session_id=$first.session_id} | ConvertTo-Json)
$followup.highlights
```

追问会重新调用原项目的 `IsIdentifyingCode` 验证器；没有识别码的图只会返回明确原因，
不会把普通顶点误标成识别码。页面中的高亮结果也保留原图的边、编号和图 ID。

`GET /api/openapi.json` 提供接口概览。默认搜索器是离线参考文献，避免没有网络时
任务失败；如需在线搜索，可运行：

```powershell
go run ./agent/cmd/agent -search-url 'https://api.openalex.org/works'
```

如果配置了 OpenAI-compatible chat-completions 服务，还可以启用受限模型工具调用：

```powershell
$env:GRAPH_AGENT_MODEL_URL = 'https://api.example.com/v1'
$env:GRAPH_AGENT_MODEL = 'your-model'
$env:GRAPH_AGENT_API_KEY = 'your-key'
go run ./agent/cmd/agent
```

模型只能调用生成、分析、文献搜索和 Agent 存储器工具，不会执行任意 shell 命令；
程序源码会被保存和返回，但不会被 Agent 自动执行。

### 按需启用：文献知识卡片 skill

Skill 位于 [agent/skills/literature-knowledge-card/SKILL.md](agent/skills/literature-knowledge-card/SKILL.md)。
仅在当前用户请求明确选择时加载：页面勾选“本次制作文献知识卡片”、API 设置
`skill: "literature-knowledge-card"`，或以 `$literature-knowledge-card` 开头发送消息。
勾选只用于一次发送，下一轮默认关闭；普通文献搜索、历史会话和文献正文都不会自动启用。
Codex skill 元数据同样设置了 `allow_implicit_invocation: false`。

每篇文献生成一张卡片，包含：标题、作者、关键词、摘要、主要结果（定理、引理、
命题、算法或实验等，含结论、条件、证明思路及原文位置）和文献链接。
模型根据文献贡献判断哪些属于主要结果。结果同时记录资料来源、阅读范围和局限，
以 `knowledge_card` 类型保存；页面可查看、导出 Markdown/JSON 或从存储器再次读取。

来源支持两种流程：

- 用户提供：页面“提供文献”中粘贴文本/摘要/节选并附链接，或通过 API 的
  `literature_sources` 提交。可让模型读取用户明确指定的存储器文献记录。
- 模型检索：显式启用 skill 后要求搜索某个主题，模型调用现有 `search_literature`
  工具，再根据搜索所得内容概括。在线检索需要配置 `GRAPH_AGENT_SEARCH_URL`；
  默认离线参考资料不会被当成论文全文。

只有元数据或摘要时，卡片会标明未取得正文，不编造定理、引理或证明；原文未提供
的作者和链接会留空并说明。现有服务不自动提取 PDF 全文，用户可提供抽取后的文本。
此功能需要配置模型 API；未配置模型时会提示如何启用，不伪造卡片结果。

```powershell
# 自行搜索并制作卡片：只有本次显式请求会启用。
$request = @{message='请检索 identifying codes 的相关论文并整理成知识卡片';skill='literature-knowledge-card'}
Invoke-RestMethod http://localhost:8080/api/chat -Method Post -ContentType 'application/json; charset=utf-8' -Body ([Text.Encoding]::UTF8.GetBytes(($request | ConvertTo-Json)))

# 用户提供材料；下面的资料仅为功能演示，不是真实出版文献。
$request = @{
    message='请概括主要结果及证明思路'
    skill='literature-knowledge-card'
    literature_sources=@(@{
        title='示例讲义：树的边数'
        authors=@('示例作者')
        url='https://example.org/tree-notes'
        content_level='excerpt'
        text='定理：n个顶点的有限树有n-1条边。证明：对n归纳；单点树无边；删除叶子后应用归纳假设，再补回一条边。'
    })
}
$result = Invoke-RestMethod http://localhost:8080/api/chat -Method Post -ContentType 'application/json; charset=utf-8' -Body ([Text.Encoding]::UTF8.GetBytes(($request | ConvertTo-Json -Depth 6)))
$result.knowledge_cards
```

`content_level` 支持 `metadata`、`abstract`、`excerpt`、`full_text`，是对实际提供文本的说明。
单篇文本上限为 256 KiB，一次至多 8 篇、总计 512 KiB；较长论文可提供所需章节。
读取范围不足整篇时不会宣称已阅读全文。知识卡片工具只对当前显式选择开放，
通用 `store_artifact` 不能绕过该门槛创建 `knowledge_card`。
