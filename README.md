# mongo-cli 0.2.0

A MongoDB command-line client written in Go. Its interactive shell and standalone subcommands use the official MongoDB Go Driver v2 for querying, troubleshooting, and automation.

## Downloads

Download the build that matches your operating system and processor. [GitHub Releases](https://github.com/sevico/mongo-cli/releases/latest)

| Operating system | x64 (Intel / AMD) | ARM64 |
| --- | --- | --- |
| Windows | [Download EXE](https://github.com/sevico/mongo-cli/releases/latest/download/mongo-cli-windows-amd64.exe) | [Download EXE](https://github.com/sevico/mongo-cli/releases/latest/download/mongo-cli-windows-arm64.exe) |
| Linux | [Download tar.gz](https://github.com/sevico/mongo-cli/releases/latest/download/mongo-cli-linux-amd64.tar.gz) | [Download tar.gz](https://github.com/sevico/mongo-cli/releases/latest/download/mongo-cli-linux-arm64.tar.gz) |
| macOS | [Download for Intel](https://github.com/sevico/mongo-cli/releases/latest/download/mongo-cli-macos-amd64.tar.gz) | [Download for Apple silicon](https://github.com/sevico/mongo-cli/releases/latest/download/mongo-cli-macos-arm64.tar.gz) |

On Windows, run the downloaded `.exe` directly. Rename it to `mongo-cli.exe` to use the PowerShell examples below. On Linux and macOS, extract the archive and run `./mongo-cli --version`. The release page also provides `SHA256SUMS.txt` and `THIRD_PARTY_NOTICES.txt`.

## Quick Start in PowerShell

Run these commands from the directory containing `mongo-cli.exe`. Replace the example URI with your MongoDB connection string.

```powershell
$env:MONGODB_URI = 'mongodb://127.0.0.1:27017/mongo_cli_demo'
.\mongo-cli.exe ping
.\mongo-cli.exe show dbs
.\mongo-cli.exe show collections
.\mongo-cli.exe shell
```

The client takes the connection URI from `--uri`, then `MONGODB_URI`, then `mongodb://127.0.0.1:27017`. It selects the target database from `--db`, then the database name in the URI path, then `test`. Authentication follows the URI settings, including `authSource`. Each database operation has a 10-second timeout by default. Adjust it with an option such as `--timeout 30s`.

## Quick Start on Linux

Run `uname -m` to check your architecture. Use `mongo-cli-linux-amd64.tar.gz` on `x86_64` or `mongo-cli-linux-arm64.tar.gz` on `aarch64`. Set `asset` to the matching filename.

```bash
asset=mongo-cli-linux-amd64.tar.gz
curl -fL -o "$asset" "https://github.com/sevico/mongo-cli/releases/latest/download/$asset"
tar -xzf "$asset"
./mongo-cli --version
```

Replace the example URI with your MongoDB connection string, then check the connection and start the interactive shell.

```bash
export MONGODB_URI='mongodb://127.0.0.1:27017/mongo_cli_demo'
./mongo-cli ping
./mongo-cli show dbs
./mongo-cli show collections
./mongo-cli shell
```

Enter `exit` to return to Bash. To query `orders` from a script, save the filter to a file and request one document per line with `--output ndjson`.

```bash
printf '%s\n' '{"status":"paid"}' > paid.ejson
./mongo-cli --db mongo_cli_demo find orders \
  --filter-file paid.ejson --limit 10 --output ndjson
```

## Interactive Shell

Enter these commands at the `shell` prompt. `use` sets the database for subsequent commands in the current session.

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

| Method | Arguments and behavior |
| --- | --- |
| `find(filter, projection)` | Both arguments are optional. Chain `.sort({...})`, `.skip(n)`, and `.limit(n)`, with an optional `.toArray()` at the end. |
| `findOne(filter, projection)` | Both arguments are optional. Returns `null` when no document matches. |
| `aggregate(pipeline)` | Pass an array of pipeline stages. You can append `.toArray()`. |
| `insertOne(document)` / `deleteOne(filter)` | Insert one document or delete one matching document. |
| `updateOne(filter, update, options)` | Pass an update document or pipeline. The optional third argument accepts `{upsert: true}`. |
| `replaceOne(filter, replacement, options)` | Replace one matching document. The optional third argument accepts `{upsert: true}`. |

Object keys can be unquoted, and strings can use single or double quotes. Expressions support regular expression literals, Extended JSON values, and the `ObjectId`, `ISODate`, `NumberInt`, `NumberLong`, and `NumberDecimal` constructors. For collection names with hyphens, use `db.getCollection('order-items')` or `db['order-items']`. The `...` prompt waits for the rest of a multiline expression.

You can also run the scripting subcommands in the shell, such as `find orders --filter {"status":"paid"}` and `command --body {"dbStats":1}`. Enter `help` for a list of commands or `help find` for options specific to the `find` subcommand. When reading commands from standard input, `shell` exits with a nonzero status on the first error.

## Scripting

The CLI can read filters, sort specifications, aggregation pipelines, and write payloads from UTF-8 files, including files with a byte order mark (BOM). This PowerShell example saves a filter to a file and checks the exit code before parsing the results.

```powershell
Set-Content -LiteralPath .\paid.ejson -Value '{"status":"paid"}' -Encoding utf8
$rows = .\mongo-cli.exe --db mongo_cli_demo find orders --filter-file .\paid.ejson --limit 10 --output ndjson
if ($LASTEXITCODE -ne 0) { throw "MongoDB query failed with exit code $LASTEXITCODE" }
$rows | ForEach-Object { $_ | ConvertFrom-Json }
```

| Command | Arguments and behavior |
| --- | --- |
| `ping` | Check whether the server responds. |
| `show dbs`, `show collections` | List databases or the collections in the current database. |
| `find <collection>` | `--filter`, `--sort`, and `--limit`. Use `--limit 0` to return all matches. |
| `aggregate <collection>` | Pass an array of aggregation stages with `--pipeline`. |
| `insert-one <collection>` | `--document` |
| `update-one <collection>` | `--filter` and `--update`. Use MongoDB update operators such as `$set` in the update document. |
| `delete-one <collection>` | `--filter` |
| `command` | The first key in `--body` is the server command name. Pass `--cursor` to read subsequent batches from a cursor-returning command. |

Each option that takes JSON has a corresponding `-file` option, such as `--pipeline-file`, `--document-file`, `--update-file`, and `--body-file`. `update-one` and `delete-one` require an explicit filter. Write results include the acknowledgment status and, where applicable, the inserted ID or the counts of matched, modified, or deleted documents.

Standalone commands default to `json` output. Queries and list commands return arrays, and single-result commands return objects. With `ndjson`, each document occupies one line. A successful query with no matches produces zero lines. The interactive shell defaults to `pretty`, which displays indented JSON. Use `--canonical` to preserve BSON types such as `ObjectId`, `Decimal128`, `Int64`, and dates. Results go to standard output, and errors go to standard error. If fetching a later batch fails, use the nonzero exit code to identify any results received so far as partial.

## Build from Source

Use Go 1.26 or later. Build from the directory containing `go.mod`.

```powershell
go build -trimpath -o mongo-cli.exe .
.\mongo-cli.exe --version
```

On Linux, build and run the executable from the same directory.

```bash
go build -trimpath -o mongo-cli .
./mongo-cli --version
```

Release binaries use the official MongoDB Go Driver `v2.10.1`. The release workflow runs version and help checks on the target architectures for Windows, Linux, and macOS. The PowerShell integration checks ran against a SCRAM-enabled MongoDB Community 8.0.38 standalone server. They cover writing through the interactive shell and reading the results back with a scripting subcommand, as well as queries, aggregation, inserts, updates, deletes, cursor-returning commands, and Extended JSON round trips.
