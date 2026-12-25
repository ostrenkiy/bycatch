# Third-party modules

Bycatch itself is licensed under Apache-2.0 (`LICENSE`). These are the modules compiled into the
`bycatch` binary, derived with

```
go list -deps -f '{{with .Module}}{{.Path}} {{.Version}}{{end}}' ./cmd/... | sort -u
```

and each licence read from the licence file of that version in the module cache
(`go env GOMODCACHE`).

| Module | Version | Licence | File read |
| --- | --- | --- | --- |
| github.com/BurntSushi/toml | v1.6.0 | MIT | `COPYING` |
| github.com/dustin/go-humanize | v1.1.0 | MIT | `LICENSE` |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause | `LICENSE` |
| github.com/mattn/go-isatty | v0.0.24 | MIT | `LICENSE` |
| github.com/ncruces/go-strftime | v1.1.0 | MIT | `LICENSE` |
| github.com/remyoudompheng/bigfft | v0.0.0-20230129092748-24d4a6f8daec | BSD-3-Clause | `LICENSE` |
| github.com/spf13/pflag | v1.1.0 | BSD-3-Clause | `LICENSE` |
| golang.org/x/image | v0.47.0 | BSD-3-Clause, with Google's patent grant | `LICENSE`, `PATENTS` |
| golang.org/x/sys | v0.49.0 | BSD-3-Clause, with Google's patent grant | `LICENSE`, `PATENTS` |
| golang.org/x/text | v0.43.0 | BSD-3-Clause, with Google's patent grant | `LICENSE`, `PATENTS` |
| modernc.org/libc | v1.80.1 | BSD-3-Clause | `LICENSE`, `LICENSE-3RD-PARTY.md` |
| modernc.org/mathutil | v1.7.1 | BSD-3-Clause | `LICENSE` |
| modernc.org/memory | v1.12.1 | BSD-3-Clause | `LICENSE`, `LICENSE-GO`, `LICENSE-MMAP-GO`, `LICENSE-LOGO` |
| modernc.org/sqlite | v1.64.0 | BSD-3-Clause | `LICENSE`, `LICENSE-SQLITE`, `LICENSE-3RD-PARTY.md` |

The list is for darwin. For linux/amd64 and linux/arm64 the same command lists the same
modules without `github.com/mattn/go-isatty` and `github.com/ncruces/go-strftime`.

Code from other sources that reaches the binary inside these modules, as their own notice
files state:

- `modernc.org/sqlite` contains SQLite, translated from C to Go. SQLite is in the public
  domain (`LICENSE-SQLITE`). The module also ships sqlite-vec (MIT, `LICENSE-SQLITE_VEC`)
  in its `vec` package, which Bycatch does not import, so it is not in the binary.
- `modernc.org/libc` contains parts of Go (BSD-3-Clause), musl libc (MIT), go-netdb (MIT)
  and NixOS/nixpkgs (MIT), listed in its `LICENSE-3RD-PARTY.md`.
- `modernc.org/memory` contains code from Go (BSD-3-Clause, `LICENSE-GO`) and mmap-go
  (BSD-3-Clause, `LICENSE-MMAP-GO`); `LICENSE-LOGO` only credits the source of its logo.
- The Go standard library, with the copies of golang.org/x/crypto, x/net and x/text that it
  vendors, is BSD-3-Clause.

All of these licences are permissive (MIT, BSD-3-Clause, public domain); none is
copyleft, and none needs flagging. The module graph (`go list -m all`) also contains
`github.com/hashicorp/golang-lru/v2`, which is MPL-2.0, as a requirement of
`modernc.org/libc`; no package of it is compiled into the binary or into Bycatch's tests.

Two typefaces are in the binary for the picture of `bycatch digest --picture`, cut down to the letters it
needs: Schibsted Grotesk and JetBrains Mono, both under the SIL Open Font License 1.1. Their
licences are beside them in `internal/picture/fonts`.

Redistributing the binary means carrying the copyright notices and licence texts of the
MIT and BSD modules above, which are in the module cache at the paths listed.
