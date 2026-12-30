# Golinks

Smart bookmarks for your browser's address bar. Type `jf` to open Jellyfin, `gh some project` to search GitHub, and anything else to search as usual.

It is a new implementation of [prologic/golinks](https://git.mills.io/prologic/golinks), and replaces the `brokenscripts/golinks` Docker image using the same commands, settings and data directory.

## Run it

```bash
go run . -dbpath ./search.db
```

Open http://localhost:8000 to see and edit your links. Then set your browser's default search engine to `http://localhost:8000/?q=%s`.

**There is no login.** Anyone who can reach the server can change its links, so keep it on a private network. Requests that browsers report as coming from other websites can't change links.

## Commands

| Command | What it does |
|---|---|
| `add [name] [url]` | Adds or replaces a link. `%s` in the URL becomes what you type after the name. |
| `remove [name]` | Removes a link. |
| `list` | Shows all links and commands. |
| `help` | Shows how to use golinks. |
| `date`, `time` | Show the date and time in UTC, and the time in the server's time zone (`TZ`). |
| `ping` | Replies with `pong` and the UNIX timestamp. |

## Settings

Set these as flags, environment variables or lines in a config file (`bind 127.0.0.1:8000`). Flags win over environment variables, which win over the file.

| Flag and file | Environment | Default |
|---|---|---|
| `bind` | `BIND` | `0.0.0.0:8000` |
| `baseURL` | `BASEURL` | `http://localhost:8000` |
| `dbpath` | `DBPATH` | `search.db` |
| `title` | `TITLE` | `Search` |
| `searchURL` | `SEARCHURL` | Google search |
| `suggestURL` | `SUGGESTURL` | Google suggestions |
| `config` | `CONFIG` | none |

`GET /healthz` returns `ok` for health checks.

## Move from the original image

1. Stop the original container and back up its data directory.
2. Point `DBPATH` at that directory.

On first start, golinks imports the links and saves them to `links.json` in the same directory. It leaves the original's files alone, so you can go back, but links added after the move won't be in the original.

## Differences from the original

- What you type is escaped, so searches such as `c++ & c#` arrive intact.
- A link with `%s` works without a query: `%s` becomes empty rather than being sent as is.
- Extra words after a link that has no `%s` are ignored rather than breaking the URL, and every `%s` is filled in, not only the first.
- Names ignore case everywhere. The original saved `add Foo` under a name it could never find.
- `add` rejects incomplete URLs and the names of built-in commands.
- `/debug/stats` and `/debug/metrics` are gone.

## Development

```bash
go test ./...
```

There are no dependencies outside the Go standard library.
