# Golinks

Smart bookmarks for your browser's address bar. Type `jf` to open Jellyfin, `gh some project` to search GitHub, and anything else to search as usual.

It is a new implementation of [prologic/golinks](https://git.mills.io/prologic/golinks), and replaces the `brokenscripts/golinks` Docker image using the same commands, settings and data directory.

## Run it

```yaml
services:
  golinks:
    image: tsmithscott/golinks:latest
    restart: unless-stopped
    ports:
      - "8000:8000" # change the first number to use another port
    volumes:
      - golinks:/search.db
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]

volumes:
  golinks:
```

No settings are required. Open golinks to see and edit your links. Then set your browser's default search engine to `http://golinks.lan:8000/?q=%s`.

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
| `baseURL` | `BASEURL` | the address you open, including through a reverse proxy |
| `dbpath` | `DBPATH` | `search.db`, or `/search.db` in the image |
| `title` | `TITLE` | `Golinks` |
| `searchURL` | `SEARCHURL` | Google search |
| `suggestURL` | `SUGGESTURL` | Google suggestions |
| `config` | `CONFIG` | none |

In Docker, leave `BIND` alone and choose the port with `ports`. The container always listens on 8000.

Set `BASEURL` only if the help page shows the wrong address, which happens when a reverse proxy doesn't send `X-Forwarded-Proto` or changes the host name without sending `X-Forwarded-Host`.

`GET /healthz` returns `ok` for health checks.

## Move from the original image

1. Stop the original container and copy its data directory, so that the original stays untouched:

   ```bash
   sudo cp -r /path/to/old/data ./golinks-data
   sudo chown -R 65532:65532 ./golinks-data
   ```

   The `chown` is needed because the original ran as root and this image does not.
2. Mount the copy by using `./golinks-data:/search.db` as the volume.

On first start, golinks imports the links and saves them to `links.json` in the same directory. It leaves the original's files alone, so you can go back, but links added after the move won't be in the original.

## Differences from the original

- What you type is escaped, so searches such as `c++ & c#` arrive intact.
- A link with `%s` works without a query: `%s` becomes empty rather than being sent as is.
- Extra words after a link that has no `%s` are ignored rather than breaking the URL, and every `%s` is filled in, not only the first.
- Names ignore case everywhere. The original saved `add Foo` under a name it could never find.
- `add` rejects incomplete URLs and the names of built-in commands.
- `/debug/stats` and `/debug/metrics` are gone.

## Updates

Dependabot checks weekly for new versions of the base images and Go modules. When the tests pass, its pull request merges itself and a new image is published to [Docker Hub](https://hub.docker.com/r/tsmithscott/golinks) as `latest`. Updates to the GitHub Actions come monthly and need merging by hand, because GitHub doesn't let a workflow change workflows. They don't affect the image, but don't leave one open: after 90 days without anyone touching its pull requests, Dependabot pauses all updates.

If your container manager can update containers on a schedule, turn that on for golinks. Otherwise, your server gets the new image when you pull:

```bash
docker compose pull && docker compose up -d
```

## Development

```bash
go run . -dbpath ./search.db
go test ./...
```

There are no dependencies outside the Go standard library.

## Licence

[MIT](LICENSE). [NOTICE](NOTICE) has the licences of the original golinks, the bundled fonts and the Go standard library.
