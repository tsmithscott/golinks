# Golinks

Smart bookmarks for your browser's address bar. Type `jf` to open Jellyfin, `gh home assistant` to search GitHub, and anything else to search as usual.

![The golinks page, with a search box above a list of links](https://raw.githubusercontent.com/tsmithscott/golinks/main/docs/images/links-light.png)

- **Short names for anything.** Open a page by name, or pass on what you type after the name to a site's search.
- **A page to manage your links.** Add, edit and delete links there, and undo a mistake with one click.
- **Nothing to configure.** It is one small container for amd64 and arm64, with no database and no required settings.
- **Drop-in for `brokenscripts/golinks`.** It uses the same commands and settings, and [imports your links](https://github.com/tsmithscott/golinks#move-from-the-original-image).

[Source on GitHub](https://github.com/tsmithscott/golinks) · [Image on Docker Hub](https://hub.docker.com/r/tsmithscott/golinks)

## Quick start

1. Save this as `compose.yaml` and run `docker compose up -d`:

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

2. Open `http://<your server>:8000` to see and edit your links. It starts with a few common searches.
3. Add `http://<your server>:8000/?q=%s` to your browser as a search engine, and make it the default.

> **There is no login.** Anyone who can reach the server can change its links, so keep it on a private network. Requests that browsers report as coming from other websites can't change links.

## Using it

Type in the address bar, or in the box on the golinks page. The page tells you what Enter will do:

![Typing "gh home assistant" shows the GitHub search that Enter opens](https://raw.githubusercontent.com/tsmithscott/golinks/main/docs/images/search.png)

| You type | What happens |
|---|---|
| `jf` | Opens the link named `jf`. |
| `gh home assistant` | Opens the `gh` link, with `home assistant` in place of `%s`. |
| `weather tomorrow` | Searches the web, because no link is named `weather`. |

To add a link, use **Add link** on the page or the `add` command. Put `%s` in the URL where the words after the name should go:

![Adding a link named "so" that searches Stack Overflow](https://raw.githubusercontent.com/tsmithscott/golinks/main/docs/images/add.png)

The page follows your system's light or dark mode:

![The golinks page in dark mode](https://raw.githubusercontent.com/tsmithscott/golinks/main/docs/images/links-dark.png)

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

This README is also the overview on Docker Hub, and is copied there when it changes on `main`. Images and links in it need full addresses to work there.

Golinks is a new implementation of [prologic/golinks](https://git.mills.io/prologic/golinks), which the `brokenscripts/golinks` image packages.

## Licence

[MIT](https://github.com/tsmithscott/golinks/blob/main/LICENSE). [NOTICE](https://github.com/tsmithscott/golinks/blob/main/NOTICE) has the licences of the original golinks, the bundled fonts and the Go standard library.
