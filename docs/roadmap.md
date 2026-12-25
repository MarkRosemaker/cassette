# Roadmap

Work not yet done. An entry is deleted once it is.

## Replaying a value masked in part

A masked value matches any other only where all of it is masked: a query
parameter, a segment of a path, a string in JSON or a header. Where
`MaskValues` masks part of one, as in `state=v1-******`, the call the recording
was made of no longer matches it when replayed.
