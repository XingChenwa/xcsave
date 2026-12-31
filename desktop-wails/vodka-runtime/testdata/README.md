# Synthetic VODKA interoperability data

`fixture.zip` contains only deliberately invented keys, small synthetic game payloads, and container files for automated tests. It is not a real player's save or a source of game keys. Production key identity validation stays enabled.

The original folder fixture uses the existing upstream test layout. `synthetic-ps5.asav` was created from `edited.jsav`, the same invented keys and the fixture's v3 ASAV template using unchanged Save Garage 1.68.0 `platforms.make_asav(..., 'SARC0001', version=1, template=...)`. Upstream decode was required to return the identical JSAV. Tests check that the client can fit this v1 source into its v2 destination without changing its inner story.

No user-uploaded archives or configuration files belong in this fixture or in production packages.

`native-template.asav` is an Xbox v2 container made from the existing synthetic
Go codec `golden.zip` manual template through its existing test helper. Generate
it with the optional `TestPrepareNativeVodkaFixture` test and an explicit
`XCSAVE_NATIVE_VODKA_FIXTURE` output path. The native client integration tests
use this template and the original Go golden JSAV / ASAV vectors. They no
longer disable an identity check or depend on imported test key files.
