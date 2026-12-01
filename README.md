# tile

`tile` is the command line for [tile.md](https://tile.md). Write Markdown in any editor, keep it in
Git, and publish it with one command. One static binary for macOS, Linux and Windows; no runtime to
install.

## Install

macOS and Linux:

```sh
curl -fsSL https://raw.githubusercontent.com/PatrikFehrenbach/tile-cli/main/install.sh | sh
```

With Go:

```sh
go install github.com/PatrikFehrenbach/tile-cli/cmd/tile@latest
```

Windows: download `tile_windows_amd64.zip` from the
[releases](https://github.com/PatrikFehrenbach/tile-cli/releases) and put `tile.exe` on your `PATH`.

## Sign in

Create a personal API token in tile.md under **Settings → API tokens** (read scope; add write scope to
publish), then:

```sh
tile login --token <token>
```

The token is saved in `~/.config/tile/config.json`, readable only by you. `TILE_TOKEN`,
`TILE_SERVER` and `TILE_ORG` override the saved values, which suits CI.

## Publish a blog from Markdown

Each workspace has a blog at `https://<workspace>.tile.md/blog/`.

```sh
tile blog info              # the blog's address and feed
tile blog push posts/       # create or update a post for every .md file
tile blog push --dry-run    # list what would be sent
tile blog pull backup/      # download every post with its front matter
```

A post is a Markdown file with optional front matter:

```markdown
---
title: Hello world
date: 2026-12-01
tags: [news, release]
description: One sentence for the post list and the feeds.
cover: https://example.com/cover.png
draft: false
---

Write the post in Markdown.
```

- The post's address is `slug:` from the front matter, or else the file name: `hello-world.md`
  becomes `/blog/hello-world/`. Pushing the same address again updates the post.
- Without `title:`, the first `# Heading` is the title.
- `date:` orders posts, and a future date schedules one. `draft: true` hides a post.
- Hidden files and folders, `README.md` and `SUMMARY.md` are skipped.

### Publish from GitHub Actions

```yaml
on:
  push:
    branches: [main]
jobs:
  blog:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: curl -fsSL https://raw.githubusercontent.com/PatrikFehrenbach/tile-cli/main/install.sh | sh
      - run: tile blog push posts/
        env:
          TILE_TOKEN: ${{ secrets.TILE_TOKEN }}
```

## Documentation sites

```sh
tile sites                          # list sites
tile pull handbook                  # sections as Markdown + SUMMARY.md, in ./handbook
tile status handbook                # local changes and Git Sync status
tile push handbook -m "Fix install steps"   # send changes as a change request
tile publish handbook               # publish a new release
```

Also: `tile openapi publish NAME FILE` and `tile integration publish [PATH]`.

## Develop

```sh
go test ./...
go build -o tile ./cmd/tile
```

Releases: push a tag such as `v0.2.0`; GitHub Actions builds every platform and attaches the archives.

## License

MIT
