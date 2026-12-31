# Pending ksid release notes

- Building now requires Go 1.27.5 or later.
- `InitIDSlice` takes effect on the next `NewID` call. Calling it after an ID
  was issued could return IDs from another instance's partition until the
  clock advanced.
- `ID.AppendText` implements `encoding.TextAppender` for appending the compact
  ID text to a caller-supplied buffer.
