# Examples

Run these from the repository root. Both examples use synthetic coins
and demo keys. They build and validate bundles offline and do not submit
transactions or query coin state.

| Command | What it shows |
| --- | --- |
| `go run ./examples/send` | Build and sign an XCH payment with change and a fee. Validate the bundle and inspect its outputs. |
| `go run ./examples/cat` | Issue a CAT, build and sign a transfer with an XCH fee, and recover the recipient's lineage proof from the parent spend. |
