# third_party

`glamour/` is charm.land/glamour/v2 v2.1.0 (MIT, see its LICENSE) with one change:
`ansi/codeblock.go` renders code blocks without chroma syntax highlighting. Chroma's package
initialisation costs about 18 ms at every start of the binary, which every CLI command paid,
and Mysterion's theme draws code in plain ink anyway. `go.mod` points at this copy with a
`replace`. To return to upstream, delete the `replace` line and this folder.
