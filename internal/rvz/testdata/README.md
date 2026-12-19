# RVZ fixtures

`zstd.rvz` and `none.rvz` hold the GameCube disc of `fixtureISO` (`fixture_test.go`): 4 MiB with a header, counting
bytes, zeroes and 2 MiB of disc padding, which Dolphin stores packed as seeds. Made with Dolphin 2609b's
`dolphin-tool`:

```sh
RVZ_WRITE_ISO=fixture.iso go test ./internal/rvz -run TestWriteFixtureISO
dolphin-tool convert -i fixture.iso -o zstd.rvz -f rvz -c zstd -l 5 -b 32768
dolphin-tool convert -i fixture.iso -o none.rvz -f rvz -c none -b 131072
```

Wii partitions (hashed and encrypted again) cannot be made up this way: they were checked byte for byte against
`dolphin-tool convert -f iso` of real discs with `TestMatchesDolphin`.
