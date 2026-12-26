- **Mock** a client in tests with `cassette.Replay(ias)`: each request is
  answered from the recording it matches, by method, URL with its query in any
  order, and body, compared as JSON. Any other request fails with
  `cassette.ErrNoInteraction`, without touching the network.
- **Record** with `cassette.Replay(ias, cassette.RecordMisses(nil))`: a request
  without a recording is sent and recorded, and `Recorder.Interactions` holds
  every call, ready for `Interactions.WriteFile`.
- **Test strictly** with `cassette.InOrder()` and `cassette.CompareHeaders(...)`:
  every call must match the next recording, headers included, and
  `Recorder.Unused` tells which recordings were never called. A multipart form,
  whose body is not recorded, matches by its `Content-Type` but for the
  boundary, which the writer chooses at random.
- **Masking**: writing a file always masks credentials first, in headers, in
  bodies of JSON and forms, in query values and as a URL's password, as
  `Interactions.Mask` does: a member or parameter such as `password`,
  `access_token` or `apiToken`, and a header whose name ends in a word such as
  `Token`, `Key` or `Secret`, as `X-Finnhub-Token`, whatever the API calls it. `AddInteraction`
  and `Interaction.Mask` also mask the headers `MaskHeaders` names and the keys
  `MaskKeys` names, as the one an API names to carry its key, and the values
  `MaskValues` gives, wherever they occur in a header, a body of any kind or
  the URL, as a session an API carries as a segment of its path. In a body that
  is neither JSON nor a form, such as XML, only those values are masked: read
  such a recording before you commit it.
- **Once per call**: `AddInteraction` writes a call to a file only if it is not
  in it yet, so a failure that recurs is recorded once.
- **Large bodies**: a body that is not text is never read or written, only
  marked `bodyOmitted`, so a download streams to its caller as it is. A JSON
  string longer than 2,048 bytes, such as an image in base64, is cut to that.
- **Stable files**: query parameters are sorted by name, so a recording does not
  change with the order a client happens to send them in.
- **Keys renamed**: a masked query value, `t=****`, matches any value of that
  parameter when replayed, whichever side holds it, so a recording may name its
  key `t=TOKEN` by hand and a test send it masked. A masked segment of a path,
  as a session `MaskValues` masked there, matches any value of that segment.
