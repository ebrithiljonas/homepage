# homepage

A small, fast page that lists your self-hosted sites. Links are edited in the
browser and take effect immediately, with no rebuild.

- **Fast:** the page is server-rendered HTML with inlined CSS and no
  JavaScript (about 2 KB gzipped for 14 links).
- **Simple:** one static Go binary, one JSON file, no database.
- **Icons:** the SVGs of [dashboard-icons](https://github.com/homarr-labs/dashboard-icons)
  (about 4000 services) are baked into the image.
- **Themes:** Tokyo Night by default. A theme is a single CSS file that only
  sets colors.

## Run

```sh
docker run -d --name homepage -p 8080:8080 -v homepage-data:/data \
  ghcr.io/ebrithiljonas/homepage:latest
```

Open <http://localhost:8080>. A bind mount instead of a named volume must be
writable by the container user (`uid 65532`): `chown 65532 ./data`.

| Variable    | Default | Meaning                                  |
| ----------- | ------- | ---------------------------------------- |
| `ADDR`      | `:8080` | Listen address                           |
| `DATA_DIR`  | `/data` | `data.json` and optional `themes/`       |
| `ICONS_DIR` | `/icons`| Directory of `<name>.svg` icon files     |

> **There is no authentication.** Anyone who can reach the page can edit it.
> Put it behind your VPN or reverse proxy auth if it is reachable from the
> internet.

## Editing

Click **Edit** at the bottom of the page (or open `/?edit`). You can rename
things in place, add, delete and reorder groups and links with the arrow
buttons, pick an icon by searching the collection (or paste an image URL),
and switch the theme with a live preview. **Save** (or Ctrl+S) stores the
change and shows the page.

If the page was changed elsewhere in the meantime, saving fails instead of
overwriting it; reload and redo the edit.

You can also edit `data/data.json` by hand. It is picked up on the next
request, and an invalid file is ignored (the last good version stays live).

```json
{
  "version": 3,
  "title": "Homelab",
  "theme": "tokyo-night",
  "groups": [
    {
      "name": "Media",
      "links": [
        { "name": "Jellyfin", "url": "https://jellyfin.example.com", "icon": "jellyfin" }
      ]
    }
  ]
}
```

`icon` is the name of an icon (the file name without `.svg`), or an `http(s)`
image URL. Without an icon, or with an unknown name, the link shows its first
letter.

## Themes

Built in: `tokyo-night`, `tokyo-night-day`, `catppuccin-mocha`, `gruvbox-dark`,
`nord`, `dracula`.

To add your own, put `<name>.css` into `DATA_DIR/themes/` (lowercase letters,
digits and dashes). It shows up in the editor right away, and a file with a
built-in's name replaces it. A theme only sets color variables, never layout:

```css
:root {
  color-scheme: dark;       /* or light */
  --bg: #1a1b26;            /* page background */
  --surface: #24283b;       /* cards */
  --surface-hover: #292e42;
  --border: #3b4261;
  --fg: #c0caf5;            /* text */
  --muted: #7982a9;         /* secondary text */
  --accent: #7aa2f7;        /* hover, focus, buttons */
  --danger: #f7768e;        /* errors in the editor (optional) */
}
```

## Develop

Needs Go. The icons are not in git; fetch them once:

```sh
scripts/fetch-icons.sh          # into ./icons
go run .                        # http://localhost:8080, data in ./data
go test ./...
```

Layout:

```
main.go             wiring and configuration
internal/store      data model, validation, atomic JSON storage
internal/page       renders the HTML
internal/themes     built-in and user themes
internal/icons      icon index
internal/server     HTTP routes, caching, compression, save API
web/                template, CSS, editor script, built-in themes (embedded)
```

To update the icon collection, change `ICONS_REV` in
`scripts/fetch-icons.sh` to a newer commit of dashboard-icons.

## CI/CD

`.github/workflows/docker.yml` runs **only when a version tag is pushed**. It
runs gofmt, vet and the tests, then builds a multi-arch (`amd64`, `arm64`)
image and publishes it to `ghcr.io/ebrithiljonas/homepage`:

```sh
git tag -a v0.1.0 -m "v0.1.0"
git push origin v0.1.0
```

- `v1.2.3` publishes `1.2.3`, `1.2` and `latest`
- a pre-release tag such as `v1.2.3-rc1` publishes only `1.2.3-rc1`
- tags must be full semver (`v0.1.0`, not `v0.1`)
- pushes to branches and pull requests do not trigger anything

To pick up base image security updates, push a new patch tag.

After the first publish, set the package visibility to public under the
package's settings if you want to pull it without a login.
