# Before distributing Noise Machine binaries

This is a preflight checklist. No package has been cleared for distribution.

APV selected [GNU GPL version 3 only](../LICENSE) for APV-owned Noise Machine code. The repository history at integration listed apv022 as the only commit author. No previous root licence was found. Authorship in Git alone cannot establish rights to every file. Keep the [third-party inventory](../THIRD_PARTY.md), upstream notices and file-specific licences intact. The UI kit and WebSocket dependency have permissive terms. So do the vendored audio components listed there except for LAME. Preserve the Opus patent notice as well. The synthetic takes in testdata retain their CC0 dedication. Songs, imports, cover art and optional models have their own provenance.

## Packaging and source

- [ ] Pin the source revision and list actual linked and embedded components per platform. Check Go dependencies, cgo build logs and the final link map. Static code can be invisible to dynamic dependency listings.
- [ ] Review the exact source headers, library versions, local changes and redistribution rights. Check generated assets, weights, presets, fonts and any added runtime separately. Stop if rights or compatibility are unclear.
- [ ] Include the root GPL, warranty disclaimer, third-party notices and complete applicable licence texts with each package. Keep notices visible to recipients, including through any existing credits display.
- [ ] Provide complete matching source, local changes, build and installation scripts, dependency sources, toolchain versions, flags and any required installation information. For downloads, offer the matching source alongside the binary and verify the links from a clean machine. See [GPLv3 sections 1 and 4–6](../LICENSE).
- [ ] Save hashes and reproduce the build and installation from that source on a clean target. Confirm distribution terms permit recipients to run modified versions. Review the result before authorizing a release separately.

## LAME and relinking

The vendored encoder uses cgo and includes C sources. Check whether the target actually links LAME. The [bundled GNU Library GPL](../internal/codec/lame/COPYING) is version 2. Headers such as [encoder.c](../internal/codec/lame/encoder.c) allow version 2 or later. Review the exact files and applicable version before shipping. Keep upstream terms and [LAME's distribution notes](../internal/codec/lame/LICENSE). Public source alone does not establish that the packaging works.

- [ ] Record the version and compatible linkage path. Review the Library GPL sections 2, 5 and 6 and the chosen version's terms. Include a prominent LAME acknowledgement and [project link](https://lame.sourceforge.io/).
- [ ] Ship the exact library source, configuration, patches, changed-file dates and build scripts under its applicable terms. Review upstream modification instructions before distributing any changes.
- [ ] For a static build, provide the application source or relinkable objects and all required build inputs, cgo glue and explicit commands to rebuild with a modified LAME. Include object files when needed. If switching to a shared library, verify the chosen licence permits that route and a compatible replacement loads.
- [ ] Check that packaging, signatures and recipient terms permit modification for personal use and reverse engineering for debugging those changes. Test replacing LAME, relinking from the supplied material, installing and encoding a known WAV. Keep logs showing that the replacement was used.
