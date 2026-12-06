# mongo-cli 0.2.0

用 Go 编写的 MongoDB 命令行客户端。交互模式和独立子命令共用 MongoDB 官方 Go Driver v2，适合终端查库、排障和脚本调用。

## 下载

在 [GitHub Releases](https://github.com/sevico/mongo-cli/releases/latest) 选择与你的系统和处理器匹配的文件。

| 系统 | x64（Intel / AMD） | ARM64 |
| --- | --- | --- |
| Windows | [下载 EXE](https://github.com/sevico/mongo-cli/releases/latest/download/mongo-cli-windows-amd64.exe) | [下载 EXE](https://github.com/sevico/mongo-cli/releases/latest/download/mongo-cli-windows-arm64.exe) |
| Linux | [下载 tar.gz](https://github.com/sevico/mongo-cli/releases/latest/download/mongo-cli-linux-amd64.tar.gz) | [下载 tar.gz](https://github.com/sevico/mongo-cli/releases/latest/download/mongo-cli-linux-arm64.tar.gz) |
| macOS | [下载 Intel 版](https://github.com/sevico/mongo-cli/releases/latest/download/mongo-cli-macos-amd64.tar.gz) | [下载 Apple 芯片版](https://github.com/sevico/mongo-cli/releases/latest/download/mongo-cli-macos-arm64.tar.gz) |

Windows 可以直接运行下载的 `.exe`。下文的 PowerShell 示例使用 `mongo-cli.exe`，可将下载文件重命名为这个名字。Linux 和 macOS 的压缩包解开后运行 `./mongo-cli --version`。同一个发布页也提供 `SHA256SUMS.txt` 和 `THIRD_PARTY_NOTICES.txt`。

## 在 PowerShell 中开始

在 `mongo-cli.exe` 所在目录运行以下命令。将连接地址换成你的 MongoDB URI。

```powershell
$env:MONGODB_URI = 'mongodb://127.0.0.1:27017/mongo_cli_demo'
.\mongo-cli.exe ping
.\mongo-cli.exe show dbs
.\mongo-cli.exe show collections
.\mongo-cli.exe shell
```

连接地址按 `--uri`、`MONGODB_URI`、`mongodb://127.0.0.1:27017` 的顺序取值。数据库按 `--db`、URI 路径、`test` 的顺序取值。`--db` 指定操作目标，认证库由连接 URI 中的 `authSource` 等选项决定。每个数据库操作默认等待 10 秒，可用 `--timeout 30s` 调整。

## 交互模式

以下命令在 `mongo-cli.exe shell` 启动后的提示符里输入。`use` 切换当前会话的数据库，后续命令直接使用该数据库。

```text
use mongo_cli_demo
show collections
db.orders.insertOne({orderNo: 'demo-001', status: 'new', amount: NumberDecimal('12.50')})
db.orders.updateOne({orderNo: 'demo-001'}, {$set: {status: 'paid'}})
db.orders.find({status: 'paid'}, {_id: 0, orderNo: 1, amount: 1}).sort({amount: -1}).limit(10)
db.orders.aggregate([
  {$match: {status: 'paid'}},
  {$group: {_id: null, total: {$sum: '$amount'}}}
])
db.orders.deleteOne({orderNo: 'demo-001'})
exit
```

| 交互写法 | 支持的参数和用法 |
| --- | --- |
| `find(filter, projection)` | 筛选和投影可省略，可链式调用 `.sort({...})`、`.skip(n)`、`.limit(n)`，末尾可接 `.toArray()` |
| `findOne(filter, projection)` | 筛选和投影可省略，无匹配时返回 `null` |
| `aggregate(pipeline)` | 传入阶段数组，末尾可接 `.toArray()` |
| `insertOne(document)` / `deleteOne(filter)` | 插入或删除单条文档 |
| `updateOne(filter, update, options)` | 更新文档或更新管道，第三个参数可传 `{upsert: true}` |
| `replaceOne(filter, replacement, options)` | 替换单条文档，第三个参数可传 `{upsert: true}` |

对象键可以省略引号，字符串可以用单引号或双引号。表达式接受正则字面量、Extended JSON 类型和 `ObjectId`、`ISODate`、`NumberInt`、`NumberLong`、`NumberDecimal` 构造器。带连字符的集合名可用 `db.getCollection('order-items')` 或 `db['order-items']`。跨行输入时，`...` 提示符会等待表达式闭合。

交互模式也可直接执行下面的脚本子命令，例如 `find orders --filter {"status":"paid"}` 和 `command --body {"dbStats":1}`。输入 `help` 可查看命令，`help find` 可查看子命令的查询参数。把命令通过标准输入传给 `shell` 时，会话遇到第一个错误即返回非零退出码。

## 脚本调用

查询条件、排序、聚合管道和写入文档都可以从 UTF-8 文件读取，支持带 BOM 的文件。以下示例把筛选条件写入文件，脚本根据退出码决定是否解析输出。

```powershell
Set-Content -LiteralPath .\paid.ejson -Value '{"status":"paid"}' -Encoding utf8
$rows = .\mongo-cli.exe --db mongo_cli_demo find orders --filter-file .\paid.ejson --limit 10 --output ndjson
if ($LASTEXITCODE -ne 0) { throw "MongoDB query failed with exit code $LASTEXITCODE" }
$rows | ForEach-Object { $_ | ConvertFrom-Json }
```

| 命令 | 参数 |
| --- | --- |
| `ping` | 检查服务端是否响应 |
| `show dbs`、`show collections` | 列出数据库、当前数据库的集合 |
| `find <collection>` | `--filter`、`--sort`、`--limit`，其中 `--limit 0` 返回所有匹配项 |
| `aggregate <collection>` | `--pipeline`，传入聚合阶段数组 |
| `insert-one <collection>` | `--document` |
| `update-one <collection>` | `--filter`、`--update`，更新文档使用 `$set` 等 MongoDB 更新运算符 |
| `delete-one <collection>` | `--filter` |
| `command` | `--body`，首个键是服务端命令名。返回游标的命令加 `--cursor`，以读取后续批次 |

接受 JSON 的参数都有对应的 `-file` 选项，例如 `--pipeline-file`、`--document-file`、`--update-file` 和 `--body-file`。`update-one` 和 `delete-one` 需要显式传入筛选条件。写命令返回确认状态，以及插入 ID 或匹配、修改、删除数量。

脚本默认用 `json` 输出，查询和列表返回数组，单结果命令返回对象。`ndjson` 将多结果按每行一个文档输出，空查询成功时输出零行。`pretty` 缩进后显示 JSON，是终端交互的默认格式。启用 `--canonical` 可保留 BSON 类型，例如 `ObjectId`、`Decimal128`、`Int64` 和日期。查询数据写到标准输出，错误写到标准错误。长查询读取后续批次时发生错误，脚本应按非零退出码处理已经收到的部分结果。

## 从源码构建

在包含 `go.mod` 的目录中使用 Go 1.26 或更新版本。

```powershell
go build -trimpath -o mongo-cli.exe .
.\mongo-cli.exe --version
```

发布包使用官方 Go Driver `v2.10.1`。发布构建在 Windows、Linux 和 macOS 对应架构上运行版本和帮助命令。PowerShell 验收连接启用 SCRAM 的 MongoDB Community 8.0.38 单节点，包含交互写入后用脚本子命令读回，以及原有查询、聚合、增删改、游标命令和 Extended JSON 往返检查。
