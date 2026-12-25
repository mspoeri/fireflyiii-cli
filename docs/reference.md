# Reference

- [Command line](#command-line)
- [Settings](#settings) and [config file](#config-file)
- [Error messages](#error-messages)
- [Exit codes](#exit-codes)
- [Output](#output)
- [Batch input](#batch-input) and [batch output](#batch-output)
- [Other ways to install](#other-ways-to-install)

## Command line

```text
ff3 [global flags] <group> <verb> [flags] [arguments] [inputs]
```

For example, `ff3 --timeout 1m accounts update 1 changes.json`:

| Part | In the example | Meaning |
| --- | --- | --- |
| global flags | `--timeout 1m` | [Settings](#settings) that apply to every command |
| group | `accounts` | What you work with |
| verb | `update` | What you do with it |
| flags | none | Options of this command |
| arguments | `1` | Usually an ID |
| inputs | `changes.json` | Files with the data to send; `-` or nothing means stdin |

The order is fixed. A flag after an argument is an error.

### Verbs

`list`, `get`, `store` (create), `update` and `delete` mean the same in every group. `list-<name>` lists what belongs to
one entry: `accounts list-transaction 1` lists the transactions of account 1. The groups `insight`, `chart`, `summary`,
`search`, `autocomplete` and `data` have verbs of their own.

### Flags

- A flag can be given once. Only a flag marked `(repeatable)` in the help takes several values; repeat it for each one:
  `--accounts 1 --accounts 2`.
- `data export-transactions --accounts` is not repeatable. It takes one list: `--accounts 1,2`.
- Write `--active` or `--active=false`, not `--active false`.
- An empty value such as `--start ''`, or one of only spaces, is an error, because Firefly III would ignore the
  filter.

### Arguments and inputs

An argument that begins with a dash needs `--` in front. `ff3 tags get -- -x` reads the tag `-x`. For a file whose
name begins with a dash, write `./-name`.

JSON inputs are checked before anything is sent. An input may be up to 10 MiB. If a required input is missing, the
command fails; it does not wait for input from the terminal.

### Accepted fields

`ff3 <group> <verb> --print-fields` prints the JSON fields that a command accepts. It sends nothing and needs no
connection. It exists for every command that reads JSON, and takes no other flags or arguments. In the output, `true`
stands for a value, and a list contains the fields of one entry. For its use with `jq`, see
[Change a list inside an entry](scripting.md#change-a-list-inside-an-entry).

### List of commands

`ff3 help` shows the groups. The [list of all commands](../cmd/internal/compose/testdata/commands.golden) has one line
per command, with its flags and the API route it uses.

## Settings

| Flag | Environment variable | Name in the config file | Default | Meaning |
| --- | --- | --- | --- | --- |
| `--url` | `FIREFLY_URL` | `url` | none | Address of your Firefly III as in the browser, without `/api` |
| `--token` | `FIREFLY_TOKEN` | `token` | none | Personal access token |
| `--timeout` | `FIREFLY_TIMEOUT` | `timeout` | `30s` | How long to wait for the server, with a unit: `30s`, `2m`; `0` for no limit |
| `--config` | `FIREFLY_CONFIG` | | none | Path of the config file |
| `--log-level` | `FIREFLY_LOG_LEVEL` | `log-level` | `info` | `debug`, `info`, `warn` or `error` |
| `--log-format` | `FIREFLY_LOG_FORMAT` | `log-format` | `text` | `text` or `json` |

The command `version` has a setting of its own:

| Flag | Environment variable | Name in the config file | Default | Meaning |
| --- | --- | --- | --- | --- |
| `--short` | `FIREFLY_VERSION_SHORT` | `version.short` | `false` | Print only the version number |

If a setting is given in several places, the flag wins, then the environment variable, then the config file. An empty
environment variable counts as not set.

### Token

Prefer the config file or `FIREFLY_TOKEN` to `--token`: other users of the computer can see flags in the process list,
your shell keeps them in its history, and a token in the wrong place on the command line appears in the error message.

`ff3` hides the token in its logs and in error messages about the answers of the server. It sends the token only to the
address in `url`, because it does not follow redirects.

### Timeout

The limit applies separately to connecting, to the TLS handshake, to the wait for an answer and to each pause while
the answer arrives. The total duration of a download is not limited, and neither is sending an upload.

### Proxy

`HTTPS_PROXY` and similar variables are not used.

## Config file

A YAML file with the names from the table above, for example `~/.config/ff3.yaml`:

```yaml
---
url: https://firefly.example.com
token: paste the token here
timeout: 1m
```

The file contains your token, so make it readable only for you. `FIREFLY_CONFIG` names it:

```sh
chmod 600 ~/.config/ff3.yaml
export FIREFLY_CONFIG=~/.config/ff3.yaml
ff3 about get
```

To keep the setting, put the `export` line into the start-up file of your shell (`~/.zshrc` or `~/.bashrc`). There is no
default place: without `FIREFLY_CONFIG` or `--config`, no file is read.

A file that cannot be read or that contains an unknown name is an error. The setting of `version` goes one level deeper:

```yaml
---
version:
  short: true
```

## Error messages

Connecting:

| Message | What to check |
| --- | --- |
| `url is empty` or `token is empty` | `FIREFLY_URL` or `FIREFLY_TOKEN` is not set, or not exported |
| `url is not an http or https URL` | The address must start with `http://` or `https://` |
| `missing unit; give a unit, for example 30s or 2m` | Every number in a timeout needs a unit: `30s`, not `30`, and `1m30s`, not `1m30` |
| `invalid config file: ...` or `unknown key: ...` | `FIREFLY_CONFIG` names a file that cannot be read, or the file contains a name that is not a setting |
| `transport: ...` | No answer: wrong host or port, server down, or [timeout](#settings) too short |
| `unauthorized: Unauthenticated.; check FIREFLY_TOKEN` | The token is wrong or has expired. A [webhook ID that does not exist](known-limits.md#misleading-checks) gives the same message |
| `not found: Resource not found`, for every command | The address has a path too many, such as `/api` |
| `redirected; check FIREFLY_URL` | Often `http` instead of `https` in the address |
| `unexpected response: the server answered in a format this command does not return` | Something other than Firefly III answered, often with a web page: the wrong address, or a login page in front of Firefly III |

Running a command:

| Message | What to check |
| --- | --- |
| `unknown command` | The spelling; the message names the matching help |
| `unexpected argument "--limit"; flags go before arguments` | Write `accounts list-transaction --limit 5 1`, not `accounts list-transaction 1 --limit 5` |
| `unexpected argument "--timeout"; global flags go before the command` | Write `ff3 --timeout 5s accounts get 1`, not `ff3 accounts get 1 --timeout 5s` |
| `unknown fields: ...` | The command does not accept these JSON fields. See [Change entries](scripting.md#change-entries) |
| `duplicate fields: ...` | The JSON contains these fields twice. Remove one of each |
| `not found: Resource not found` | The ID does not exist |
| `unauthorized: This action is unauthorized.` or `forbidden` | The token is valid, but your user may not do this |
| `rejected: ...` | Firefly III refused the data. The lines below name the fields |
| `rejected; the server gives no reason` | Only for uploads: the file is empty, or Firefly III does not accept its type |
| `server error: ...` | A failure in Firefly III. See [What does not work](known-limits.md#what-does-not-work) |
| `response body is not valid JSON, not shown ...` or `response too large: ...` | The server reported success, but its answer is damaged or over 64 MiB. Do not repeat a change. Look at the result in Firefly III |

If Firefly III refuses single fields, each has a line of its own:

```text
error: firefly api: rejected: This account name is already in use.
  name: This account name is already in use.
```

To see each request with its route, status and duration, use `ff3 --log-level debug ...`.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success. With `--batch`: every line is `ok` and has no `error` |
| 1 | Firefly III refused a request or did not answer, something else answered in its place, an answer cannot be shown, a file cannot be read, a batch line is not `ok`, or a batch was interrupted |
| 2 | Wrong command, flag, input or setting. Nothing was sent |

After code 1, earlier requests of the same call may have been carried out, and the failed request too:

- If the message contains `(the request was applied)`, the failed request was carried out.
- If the message says that the request was refused, such as `rejected` or `not found`, it was not.
- After any other message, it may have been. Check in Firefly III before you repeat a change.

In a pipe you only see the code of the last command, see
[Notice errors in a pipe](scripting.md#notice-errors-in-a-pipe).

## Output

Stdout contains only the answer of Firefly III. Errors and log lines go to stderr. Commands without an answer, such as
`delete`, print nothing.

`attachments download` and the `data export-*` commands write the file to stdout, unchanged. If such a command fails,
`> july.csv` leaves an empty file behind, because the shell creates it before `ff3` starts.

A JSON answer is not printed if it is over 64 MiB or not valid JSON, for example because a PHP warning stands in front
of it. The command then fails with exit code 1, although the request was carried out, and the error contains
`(the request was applied)`. An empty answer is not an error.

## Batch input

`--batch` reads one JSON object per line, from files or stdin. Uploads, downloads and exports do not support it. For
examples, see [Many changes at once](scripting.md#many-changes-at-once).

| Key | Contains |
| --- | --- |
| `path` | The arguments, with the names in the help: `<id>` becomes `{"id": "1"}` |
| `query` | The flags, with their names in the API |
| `body` | The JSON to send |

The name in the API is the name of the flag, unless the help shows a `batch query key`. In
`ff3 help insight expense-asset`, for example, `--accounts` has the line `batch query key: accounts[]`:

```sh
echo '{"query": {"start": "2026-07-01", "end": "2026-07-31", "accounts[]": [1, 2]}}' \
  | ff3 insight expense-asset --batch
```

A line is not sent if it contains an unknown name, an empty list, an empty value in `query` (or one of only spaces), or
a key that appears twice, in `body` too. A line may be up to 10 MiB. The number of lines is not limited.

After `--batch`, `ff3` expects only file names. Flags and arguments go into the lines.

Differences from a normal call:

| | Normal call | With `--batch` |
| --- | --- | --- |
| Inputs are checked | all, before the first request | each, just before it is sent |
| One input has a mistake | nothing is sent, exit code 2 | the others are sent, exit code 1 |
| Firefly III refuses one | the call stops, exit code 1 | the others are sent, exit code 1 |

## Batch output

Each line that was read gives one line of output, in the same order:

```json
{"input":"-","line":1,"result":"ok","kind":"empty","body":null}
{"input":"-","line":2,"result":"invalid","kind":"invalid-request","error":"unknown fields: nmae"}
{"input":"-","line":3,"result":"failed","kind":"rejected","error":"This name is already in use.","fields":{"name":["This name is already in use."]}}
```

| Key | Contains |
| --- | --- |
| `input`, `line` | The file (`-` for stdin) and the line number |
| `result` | `ok`, `invalid`, `failed` or `unknown`, see [Check the results](scripting.md#check-the-results) |
| `kind` | More detail, see below |
| `body` | The answer, only if `result` is `ok` |
| `error` | The error message |
| `fields` | The messages for single fields, only if `kind` is `rejected` |

| `result` | Possible values of `kind` |
| --- | --- |
| `ok` | `json`, `binary` or `empty`: the type of the answer |
| `invalid` | `invalid-request` |
| `failed` | `unauthorized`, `forbidden`, `not-found`, `rejected`, `redirected`, `server`, `unexpected` |
| `unknown` | `transport` |

After `server` and `unexpected`, the change may have been made. After the other kinds of `failed`, it was not. If the
error of `unexpected` ends with `check FIREFLY_URL`, another server may have answered.

An `ok` line can have an `error` too: the request was carried out, but its answer was not valid JSON or too large to
show. Do not send such a line again. The exit code is then 1.

## Other ways to install

For the download of the program, see [Install](../README.md#install).

### Check the download

Every release contains the checksums of its files. Download the program under its original name, because `SHA256SUMS`
lists it by that name:

```sh
url=https://github.com/mspoeri/fireflyiii-cli/releases/latest/download
curl -fLO "$url/ff3_darwin_arm64"
curl -fLO "$url/SHA256SUMS"
shasum -a 256 --check --ignore-missing SHA256SUMS
```

```text
ff3_darwin_arm64: OK
```

On Linux, use `sha256sum` instead of `shasum -a 256`. If the program was saved as `ff3`, the message is
`no file was verified`.

If you download with a browser on a Mac, macOS refuses to run the file. Remove the mark that the browser has set:
`xattr -d com.apple.quarantine ff3_darwin_arm64`. `curl` does not set it.

Then install the file as `ff3`:

```sh
chmod +x ff3_darwin_arm64
sudo mv ff3_darwin_arm64 /usr/local/bin/ff3
```

### Homebrew

The formula `ff3` installs the latest release on macOS and Linux, for amd64 and arm64:

```sh
HOMEBREW_GITHUB_API_TOKEN=$(gh auth token) brew install mspoeri/tap/ff3
```

The formula is public, the releases are not. So each download needs a token that can read this repository. Without it,
the download fails with `The requested URL returned error: 404`.

To update, upgrade `ff3` with the token first, then everything else without it, because every formula that Homebrew
evaluates can read this variable:

```sh
HOMEBREW_GITHUB_API_TOKEN=$(gh auth token) brew upgrade mspoeri/tap/ff3
brew upgrade
```

`gh auth token` is the quick way, but this token can do much more than read the releases. Safer is a
[fine-grained token](https://github.com/settings/personal-access-tokens/new) with an expiration date, only for the
repository `fireflyiii-cli` and only with read access to "Contents". Replace `gh auth token` with a command that
reads it from your password manager.

### Container

The image is `ghcr.io/mspoeri/fireflyiii-cli/ff3`, for amd64 and arm64. Pulling it needs no login.

Pass the settings as environment variables, and use `-i` if you pipe data in:

```sh
docker run --rm -e FIREFLY_URL -e FIREFLY_TOKEN ghcr.io/mspoeri/fireflyiii-cli/ff3:latest about get
echo '{"name": "Books"}' \
  | docker run --rm -i -e FIREFLY_URL -e FIREFLY_TOKEN ghcr.io/mspoeri/fireflyiii-cli/ff3:latest categories store
```

The container does not see your files, so use stdin instead of file names. `localhost` in `FIREFLY_URL` means
the container itself, not your computer.

### Build from source

You need Git, Make and the Go version named in [go.mod](../go.mod):

```sh
git clone https://github.com/mspoeri/fireflyiii-cli.git
cd fireflyiii-cli
make build
build/bin/ff3 version
```
