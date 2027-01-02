# Changelog

## [0.272.0](https://github.com/sergiught/openfga-cli/compare/v0.271.0...v0.272.0) (2027-01-02)


### Features

* **init:** redesign the setup wizard, with mouse support and profile editing ([c4a1fee](https://github.com/sergiught/openfga-cli/commit/c4a1feea10e374c33d06b84a4e70d57ee3b299f8))
* **mappings:** backfill a store from an Auth0 tenant ([#243](https://github.com/sergiught/openfga-cli/issues/243)) ([712da3e](https://github.com/sergiught/openfga-cli/commit/712da3e87d148fa674e55bd2624a0154e5ad2130))
* **mappings:** find and fix drift between Auth0 and a store ([#244](https://github.com/sergiught/openfga-cli/issues/244)) ([39af13c](https://github.com/sergiught/openfga-cli/commit/39af13c5cca58c0f1da57c69085c43ff4cb794c5))
* **mappings:** redesign the workspace, with mouse support, undo and a preview by rule ([#286](https://github.com/sergiught/openfga-cli/issues/286)) ([0a9df68](https://github.com/sergiught/openfga-cli/commit/0a9df6877cd96fa4a15e55696a1cb66e6188000f))
* **model:** explain failed model tests through groups, exclusions and bans ([fa23595](https://github.com/sergiught/openfga-cli/commit/fa23595b9683fe004a9af2e8127996cd9622a5e6))
* **model:** show relation cost by shape as well as color in model graph ([fa23595](https://github.com/sergiught/openfga-cli/commit/fa23595b9683fe004a9af2e8127996cd9622a5e6))
* **playground:** add the missing tuple straight from a denied check ([132d47b](https://github.com/sergiught/openfga-cli/commit/132d47bca95f17257f105adaa24943a1c74e2798))
* **playground:** copy any request as curl ([e8963fe](https://github.com/sergiught/openfga-cli/commit/e8963feca269f70b1e04cf19ed5a237e3a368875))
* **playground:** explain each relation in plain words beside the diagram ([132d47b](https://github.com/sergiught/openfga-cli/commit/132d47bca95f17257f105adaa24943a1c74e2798))
* **playground:** keep sandbox changes after a crash, and reopen your last store ([e8963fe](https://github.com/sergiught/openfga-cli/commit/e8963feca269f70b1e04cf19ed5a237e3a368875))
* **playground:** preview themes live from the command palette ([f212553](https://github.com/sergiught/openfga-cli/commit/f2125530cfe20d1e3c47501606a58dc7ba8f33a8))
* **playground:** redesign the layout, with mouse support and a store overview ([f212553](https://github.com/sergiught/openfga-cli/commit/f2125530cfe20d1e3c47501606a58dc7ba8f33a8))
* **playground:** review the tuples and assertions a model change leaves behind ([132d47b](https://github.com/sergiught/openfga-cli/commit/132d47bca95f17257f105adaa24943a1c74e2798))
* **playground:** save a check as an assertion ([e8963fe](https://github.com/sergiught/openfga-cli/commit/e8963feca269f70b1e04cf19ed5a237e3a368875))
* **playground:** see why a test failed, and follow requests in the API logs ([e8963fe](https://github.com/sergiught/openfga-cli/commit/e8963feca269f70b1e04cf19ed5a237e3a368875))
* **playground:** show why access is granted or denied, in queries and in the model ([132d47b](https://github.com/sergiught/openfga-cli/commit/132d47bca95f17257f105adaa24943a1c74e2798))
* **playground:** undo a deleted tuple, and write another like the last ([f212553](https://github.com/sergiught/openfga-cli/commit/f2125530cfe20d1e3c47501606a58dc7ba8f33a8))
* **theme:** add light versions of every theme and an appearance setting ([9007889](https://github.com/sergiught/openfga-cli/commit/900788984e1b8bdc611c4e8559d1f259cadd6928))


### Bug fixes

* **api:** never send a request, or your credentials, to a server other than the configured one ([#277](https://github.com/sergiught/openfga-cli/issues/277)) ([d873d7c](https://github.com/sergiught/openfga-cli/commit/d873d7cb16030f7bec57ce272d420e8a834fa683))
* **client:** never send a write twice, and say clearly why a connection failed ([#279](https://github.com/sergiught/openfga-cli/issues/279)) ([1c86cb8](https://github.com/sergiught/openfga-cli/commit/1c86cb87fac9d0d79f1f4f1a80a78ed33dd5521d))
* **cli:** hide passwords and tokens in errors, logs and profile output ([#277](https://github.com/sergiught/openfga-cli/issues/277)) ([d873d7c](https://github.com/sergiught/openfga-cli/commit/d873d7cb16030f7bec57ce272d420e8a834fa683))
* **cli:** reject an unknown --theme when color is off ([#292](https://github.com/sergiught/openfga-cli/issues/292)) ([8a7d075](https://github.com/sergiught/openfga-cli/commit/8a7d075b889d5421420bb2a74a08d4f59aeb14b2))
* **cli:** show hidden characters in names instead of dropping them ([9007889](https://github.com/sergiught/openfga-cli/commit/900788984e1b8bdc611c4e8559d1f259cadd6928))
* **cli:** stop right away on ctrl+c at a prompt and when the terminal closes ([#278](https://github.com/sergiught/openfga-cli/issues/278)) ([f04ab77](https://github.com/sergiught/openfga-cli/commit/f04ab7755d653884a5da76f1b23ff74f1b3543b2))
* **config:** keep changes another program made, and say why a save failed ([#280](https://github.com/sergiught/openfga-cli/issues/280)) ([1ab8d4d](https://github.com/sergiught/openfga-cli/commit/1ab8d4d7d4e75bd577705ef4d60ee7acec0100dc))
* **config:** use the sign-in from the environment with a profile set to "none" ([c4a1fee](https://github.com/sergiught/openfga-cli/commit/c4a1feea10e374c33d06b84a4e70d57ee3b299f8))
* **deps:** require go 1.27.5 and bump x/net to clear govulncheck ([#259](https://github.com/sergiught/openfga-cli/issues/259)) ([7ae7eab](https://github.com/sergiught/openfga-cli/commit/7ae7eabc58236dedec0469958cedaabbf80c6d58))
* **init:** keep a profile's headers, store and model when updating it with --force ([c4a1fee](https://github.com/sergiught/openfga-cli/commit/c4a1feea10e374c33d06b84a4e70d57ee3b299f8))
* **mappings:** do not read a "#" inside an interpolation as the userset separator ([#241](https://github.com/sergiught/openfga-cli/issues/241)) ([4a82a1b](https://github.com/sergiught/openfga-cli/commit/4a82a1bdab2f258cc2c5352e50531296e37a8e03))
* **mappings:** report a cancel as canceled when it cuts off an in-flight read ([#263](https://github.com/sergiught/openfga-cli/issues/263)) ([84feca0](https://github.com/sergiught/openfga-cli/commit/84feca05f32daab9f1ea6e0e1a507006e9154f18))
* **mappings:** say when Auth0 is the one out of reach, and keep templates readable on light terminals ([#302](https://github.com/sergiught/openfga-cli/issues/302)) ([7bdd8b6](https://github.com/sergiught/openfga-cli/commit/7bdd8b6c1432040995ba1d2399e8411e4484d337))
* **mappings:** show the store id in apply when the store's name cannot be read ([#242](https://github.com/sergiught/openfga-cli/issues/242)) ([9a72f8b](https://github.com/sergiught/openfga-cli/commit/9a72f8b0404dc0b1a81db233c1b79688ecde7e83))
* **model:** stop correct list tests from failing on a busy machine ([#296](https://github.com/sergiught/openfga-cli/issues/296)) ([8354289](https://github.com/sergiught/openfga-cli/commit/8354289f4e0b52e80801571bd5e3b2c56b6643db))
* **playground:** ask a failed question again with r, and name the right key, reason and next step ([#303](https://github.com/sergiught/openfga-cli/issues/303)) ([1616f7c](https://github.com/sergiught/openfga-cli/commit/1616f7c0c1cca6dd040cc5fa80c71dbccde36867))
* **playground:** list a bulk load in Changes when a few changes follow it ([#301](https://github.com/sergiught/openfga-cli/issues/301)) ([b78b1d9](https://github.com/sergiught/openfga-cli/commit/b78b1d9b1dfc614ef8589bffd4b7974683f9bdfb))
* **playground:** offer the tuple that allows a check even when another tuple lacks context ([#298](https://github.com/sergiught/openfga-cli/issues/298)) ([f8ffb27](https://github.com/sergiught/openfga-cli/commit/f8ffb27685729e22b3a590a61c77c8ae0378cbc2))
* **playground:** save a database opened by its path after another playground has started ([#299](https://github.com/sergiught/openfga-cli/issues/299)) ([2df4303](https://github.com/sergiught/openfga-cli/commit/2df430364d19b47d3b0aea5918af83042ff279b1))
* **query:** make list-relations fail when a relation could not be checked ([#281](https://github.com/sergiught/openfga-cli/issues/281)) ([795cdb3](https://github.com/sergiught/openfga-cli/commit/795cdb3f8deae2dfda0d5d5638e5443066368026))


### Tests

* ignore the shell's OPENFGA_* and NO_COLOR settings ([#300](https://github.com/sergiught/openfga-cli/issues/300)) ([e897d6e](https://github.com/sergiught/openfga-cli/commit/e897d6e6f61deaaf9bcb78063da2c138dfdae686))
* stop network tests from failing by chance ([#295](https://github.com/sergiught/openfga-cli/issues/295)) ([ef24761](https://github.com/sergiught/openfga-cli/commit/ef2476112ba85045a1c830aecad94c0b85499c95))


### Documentation

* **mappings:** a guide to backfill and drift ([#245](https://github.com/sergiught/openfga-cli/issues/245)) ([b4e442b](https://github.com/sergiught/openfga-cli/commit/b4e442b75dac79f488bf29bd068c93651837332f))
* **site:** redesign the docs site to match the TUI ([#307](https://github.com/sergiught/openfga-cli/issues/307)) ([e1a86f2](https://github.com/sergiught/openfga-cli/commit/e1a86f23e185f79ab805c6be36cca303a9023fab))

## [0.271.0](https://github.com/sergiught/openfga-cli/compare/v0.270.0...v0.271.0) (2026-11-11)


### Features

* **playground:** compact model diagram with per-type expansion and relation-row edges ([#225](https://github.com/sergiught/openfga-cli/issues/225)) ([d296de4](https://github.com/sergiught/openfga-cli/commit/d296de449e2f1f2c53aa53380743ad6b0174e975))
* **playground:** vim-style model editor that stays fast on large models ([#233](https://github.com/sergiught/openfga-cli/issues/233)) ([4b42a22](https://github.com/sergiught/openfga-cli/commit/4b42a22243f9f63f648af6ccf3547a52292b6290))


### Bug fixes

* **deps:** require go 1.27.4 to clear govulncheck ([#234](https://github.com/sergiught/openfga-cli/issues/234)) ([c2b80d9](https://github.com/sergiught/openfga-cli/commit/c2b80d96c70e0dff858ad251d8f44565c4adfcfd))

## [0.270.0](https://github.com/sergiught/openfga-cli/compare/v0.269.0...v0.270.0) (2026-11-06)


### Features

* **model:** add model diff to report breaking and cost changes between models ([#222](https://github.com/sergiught/openfga-cli/issues/222)) ([c3b1254](https://github.com/sergiught/openfga-cli/commit/c3b12542b26621b8343362a638ea6ea052a590be))
* **playground:** open a sandbox with sample stores on the embedded server ([#217](https://github.com/sergiught/openfga-cli/issues/217)) ([ebab6c3](https://github.com/sergiught/openfga-cli/commit/ebab6c3971822f4df76e57a0d4242c9cebc63245))


### Bug fixes

* **deps:** bump klauspost/compress to v1.20.2 for GO-2026-6865 ([#218](https://github.com/sergiught/openfga-cli/issues/218)) ([4945a63](https://github.com/sergiught/openfga-cli/commit/4945a63f5f3e627c6429299e5fcb7f8cfc1807d4))


### Documentation

* **model:** add model diff demo recording and example models ([#224](https://github.com/sergiught/openfga-cli/issues/224)) ([039222a](https://github.com/sergiught/openfga-cli/commit/039222a1644f1a23425c8d5886166dd6090d0875))

## [0.269.0](https://github.com/sergiught/openfga-cli/compare/v0.268.0...v0.269.0) (2026-11-05)


### Features

* **optimize:** add model optimize and the playground optimizer ([#206](https://github.com/sergiught/openfga-cli/issues/206)) ([30ef559](https://github.com/sergiught/openfga-cli/commit/30ef559deeddd2d6781e8c006f2218516acc6f18))


### Bug fixes

* **optimize:** charge benchmark reads to the check that issued them ([#211](https://github.com/sergiught/openfga-cli/issues/211)) ([557a953](https://github.com/sergiught/openfga-cli/commit/557a953cf4ab6613a091cd02b2c7200f2f24f61c))
* **optimize:** pin the optimizer notes to OpenFGA v1.22.1 ([#210](https://github.com/sergiught/openfga-cli/issues/210)) ([54b7f01](https://github.com/sergiught/openfga-cli/commit/54b7f014445b71e90bd87c8d8398c370e4a03410))

## [0.268.0](https://github.com/sergiught/openfga-cli/compare/v0.267.0...v0.268.0) (2026-10-28)


### Features

* **agent:** ship an installable ofga agent skill ([#184](https://github.com/sergiught/openfga-cli/issues/184)) ([d7e644f](https://github.com/sergiught/openfga-cli/commit/d7e644f68c1177fdbc6a17c7652ada69fa48f85c))
* **build:** ship third-party license attribution and gate dependency licenses ([#141](https://github.com/sergiught/openfga-cli/issues/141)) ([0075851](https://github.com/sergiught/openfga-cli/commit/007585102129140dbfaff76942df278436644d6f))
* **cli:** add -o jsonl ([#178](https://github.com/sergiught/openfga-cli/issues/178)) ([0c382ca](https://github.com/sergiught/openfga-cli/commit/0c382cabde4e59a982f2d517a23d3d013f5c36c6))
* **cli:** add ofga commands, a machine-readable command catalog ([#180](https://github.com/sergiught/openfga-cli/issues/180)) ([2ee869f](https://github.com/sergiught/openfga-cli/commit/2ee869fdc76de71dce108d7b1044406c4970ce1b))
* **cli:** agent mode ([#179](https://github.com/sergiught/openfga-cli/issues/179)) ([2736aff](https://github.com/sergiught/openfga-cli/commit/2736aff4b68eb62c8af33c0650d41852b56267bf))
* **cli:** machine-readable errors with stable codes ([#177](https://github.com/sergiught/openfga-cli/issues/177)) ([648914b](https://github.com/sergiught/openfga-cli/commit/648914b28139dbeeaf1158cd7a73b68ac6db03b2))
* **cli:** publish JSON Schemas for command output ([#183](https://github.com/sergiught/openfga-cli/issues/183)) ([745ca4b](https://github.com/sergiught/openfga-cli/commit/745ca4b3926e9b3622bc9276c15b62b7fa8cff09))
* **docs:** search and read the OpenFGA docs from the CLI ([#182](https://github.com/sergiught/openfga-cli/issues/182)) ([f070294](https://github.com/sergiught/openfga-cli/commit/f070294b20b1ee604ad8542bf17378cf93b2f76e))
* **mappings:** an interactive workspace for writing mapping files ([#166](https://github.com/sergiught/openfga-cli/issues/166)) ([1ffd90c](https://github.com/sergiught/openfga-cli/commit/1ffd90ce1b637d5a3ed97dbfc8ec9f3b32144c2e))
* **mappings:** validate, test and apply mapper files ([#165](https://github.com/sergiught/openfga-cli/issues/165)) ([7a6c9ce](https://github.com/sergiught/openfga-cli/commit/7a6c9ce272d00bdfe4917485c0108884cf347ce9))
* **query:** read batch checks and contextual tuples from a file ([#181](https://github.com/sergiught/openfga-cli/issues/181)) ([a624eb8](https://github.com/sergiught/openfga-cli/commit/a624eb89ee9aeca7184aa475e59235a18faf987f))


### Bug fixes

* **agent:** normalize docs snippets and hint --dir without a home directory ([#188](https://github.com/sergiught/openfga-cli/issues/188)) ([335676b](https://github.com/sergiught/openfga-cli/commit/335676bfcf7944118f03ec4920c740de7e7ba3f5))
* **assertions:** print an empty result document when there are no assertions to test ([#193](https://github.com/sergiught/openfga-cli/issues/193)) ([568a80c](https://github.com/sergiught/openfga-cli/commit/568a80ce05e00e21cb567aec30edfad7f70704ee))
* **cli:** hide the password in an API URL in profiles output and the mappings resume hint ([#194](https://github.com/sergiught/openfga-cli/issues/194)) ([2bc0a11](https://github.com/sergiught/openfga-cli/commit/2bc0a112eeb63c6908ba162a8f6d3969ad54312e))
* **deps:** bump x/crypto and moby/go-archive to clear govulncheck ([#136](https://github.com/sergiught/openfga-cli/issues/136)) ([4dca1b7](https://github.com/sergiught/openfga-cli/commit/4dca1b7e42bf3b0373f9cf217ee3b6da85460dc0))
* **deps:** bump x/net to v0.62.0 to clear govulncheck ([#199](https://github.com/sergiught/openfga-cli/issues/199)) ([f43b929](https://github.com/sergiught/openfga-cli/commit/f43b929c573433ccf66c06427aeb54a5dae60ae6))
* **deps:** require go 1.27.2 and bump x/net to clear govulncheck ([#153](https://github.com/sergiught/openfga-cli/issues/153)) ([b878a8d](https://github.com/sergiught/openfga-cli/commit/b878a8d1f282dcc036401ee20aee590ce9864948))
* **deps:** require go 1.27.3 to clear govulncheck ([#169](https://github.com/sergiught/openfga-cli/issues/169)) ([344c85e](https://github.com/sergiught/openfga-cli/commit/344c85e2265e986fdf8718255b424e347a2c720f))
* keep agent-mode and machine-output contracts for playground, config warnings and mappings apply ([#198](https://github.com/sergiught/openfga-cli/issues/198)) ([c65928e](https://github.com/sergiught/openfga-cli/commit/c65928e78519e020cb20ddbe748aded84ce68402))
* **mappings:** name the interactive workspace in the missing-file hint and tag it not_found ([#195](https://github.com/sergiught/openfga-cli/issues/195)) ([c3526d5](https://github.com/sergiught/openfga-cli/commit/c3526d5cfcaccc8a997f8a775d772a18031c48ab))
* **mappings:** polish from a QC pass over the commands, TUI and guide ([#175](https://github.com/sergiught/openfga-cli/issues/175)) ([11ad7fc](https://github.com/sergiught/openfga-cli/commit/11ad7fc40f022aa7fe8cfd003afd9da9927677b9))
* **modeltest:** strip hidden controls from GitHub annotations ([#163](https://github.com/sergiught/openfga-cli/issues/163)) ([efdf69f](https://github.com/sergiught/openfga-cli/commit/efdf69fb034e93e9cc49586629d2c93b24976d2b))
* **playground:** keep typing in place across query-form rebuilds ([#164](https://github.com/sergiught/openfga-cli/issues/164)) ([b159530](https://github.com/sergiught/openfga-cli/commit/b1595306e9e720dfb6b4e84e3d69fac11c9d4929))
* **profiles:** hide header values in list and show output ([#187](https://github.com/sergiught/openfga-cli/issues/187)) ([d2833a7](https://github.com/sergiught/openfga-cli/commit/d2833a77d301228d46b660ef5100b3190f7fdf3c))
* **tuples:** blame only the tuple a bulk write rejected ([#176](https://github.com/sergiught/openfga-cli/issues/176)) ([58eb9a2](https://github.com/sergiught/openfga-cli/commit/58eb9a2fd7e4c0395a1d9c8467b71d2861feaf83))
* validate user references and let the last --config win ([#190](https://github.com/sergiught/openfga-cli/issues/190)) ([2d1cc10](https://github.com/sergiught/openfga-cli/commit/2d1cc103b0f46025dc19a319b5e117b5b0534907))


### Refactors

* **cmdmeta:** share each enum list with its validation ([#189](https://github.com/sergiught/openfga-cli/issues/189)) ([467429f](https://github.com/sergiught/openfga-cli/commit/467429f5deb8db26b9b3172566c758b03fc0532a))


### Tests

* **client:** check the store iterator's error in the capture tests ([#170](https://github.com/sergiught/openfga-cli/issues/170)) ([51c6f4b](https://github.com/sergiught/openfga-cli/commit/51c6f4bd3f9d8df9b440d88d1e499b009b6a8442))
* cover agent-mode refusal, cancellation and empty machine output ([#191](https://github.com/sergiught/openfga-cli/issues/191)) ([7993cf4](https://github.com/sergiught/openfga-cli/commit/7993cf47b036a5d63c0e0f3fc6499c0f993881d2))
* **e2e:** remove the shared ofga build dir after the package's tests ([#192](https://github.com/sergiught/openfga-cli/issues/192)) ([daee4a7](https://github.com/sergiught/openfga-cli/commit/daee4a704f0eddb36be78a8576bc5f67f9403b05))


### Documentation

* **agent:** cover mapping files in the agent skill and treat command output as data ([#196](https://github.com/sergiught/openfga-cli/issues/196)) ([e9c785f](https://github.com/sergiught/openfga-cli/commit/e9c785f12d1078350c3d7ec729558e73ae6d84ac))
* fix stale flag, exit-code and docs-search notes and widen the trademark disclaimer ([#197](https://github.com/sergiught/openfga-cli/issues/197)) ([1462245](https://github.com/sergiught/openfga-cli/commit/1462245da2ee9e8cdf781758c51ae83074e7d0cb))
* **mappings:** a guide to syncing events into tuples ([#167](https://github.com/sergiught/openfga-cli/issues/167)) ([51b35e3](https://github.com/sergiught/openfga-cli/commit/51b35e3a14887cd857cea5fb69e75598b82d0a66))


### Build

* generate THIRD_PARTY_LICENSES at release time instead of committing it ([#157](https://github.com/sergiught/openfga-cli/issues/157)) ([d691ad9](https://github.com/sergiught/openfga-cli/commit/d691ad920313c5f647b7f128046c00c7bc9a1c6a))

## [0.267.0](https://github.com/sergiught/openfga-cli/compare/v0.266.0...v0.267.0) (2026-08-03)


### Features

* add a GitHub Pages docs site with a demo for every command ([#49](https://github.com/sergiught/openfga-cli/issues/49)) ([eae7b78](https://github.com/sergiught/openfga-cli/commit/eae7b7864f3cb28a87f4f6dbe04926e5bd9b5612))
* **cli:** complete enumerated flag values and model IDs ([#110](https://github.com/sergiught/openfga-cli/issues/110)) ([ceab261](https://github.com/sergiught/openfga-cli/commit/ceab261066f0a2f1c04bfe3890c93fa4b29104db))
* **cli:** trace resolved config and API exchanges under --debug ([#93](https://github.com/sergiught/openfga-cli/issues/93)) ([c64da16](https://github.com/sergiught/openfga-cli/commit/c64da1608bfa9aae3c4d2c58815aff2abcc83e9a))
* default stores get to the active store and clarify two flag names ([#111](https://github.com/sergiught/openfga-cli/issues/111)) ([d617212](https://github.com/sergiught/openfga-cli/commit/d6172129bdaa8fa9bdfc44c6f22b74b39b924b8a))
* **playground:** label nav tabs with their digit keys ([#87](https://github.com/sergiught/openfga-cli/issues/87)) ([b6dfe0c](https://github.com/sergiught/openfga-cli/commit/b6dfe0ce97b06b0b5aba341f0a4623aadfaf91e5))
* **playground:** server-side /read tuple filter, shared with the CLI ([#82](https://github.com/sergiught/openfga-cli/issues/82)) ([c1a309a](https://github.com/sergiught/openfga-cli/commit/c1a309a79dfe7ec5db4f54b86cd66c49f33a0e20))
* **profiles:** manage gateway headers from the CLI ([#109](https://github.com/sergiught/openfga-cli/issues/109)) ([ab3d131](https://github.com/sergiught/openfga-cli/commit/ab3d131722e86abf90ef4e1e3d45a24d9a24a176))
* **query,stores:** add --jq, --header, stores list --name and batch-check context ([#96](https://github.com/sergiught/openfga-cli/issues/96)) ([540cfd1](https://github.com/sergiught/openfga-cli/commit/540cfd18633d137cbbb984a07922b03c2b5fe924))
* **query,tuples:** add --consistency to read commands ([#72](https://github.com/sergiught/openfga-cli/issues/72)) ([1a0e156](https://github.com/sergiught/openfga-cli/commit/1a0e1569604695dd99b98d0cb08da6656a977f04))
* **query:** add list-relations ([#73](https://github.com/sergiught/openfga-cli/issues/73)) ([5c54673](https://github.com/sergiught/openfga-cli/commit/5c54673e87697e002e9b8a91f62bdb722556cec6))
* **release:** ship completions and man pages, document release verification ([#92](https://github.com/sergiught/openfga-cli/issues/92)) ([54603ed](https://github.com/sergiught/openfga-cli/commit/54603ed2564b16a7a139f951d40b9da6a64d4c15))
* **tuples:** CSV/YAML/JSONL bulk formats, continue-on-error writes, --failed-file, parallelism ([#71](https://github.com/sergiught/openfga-cli/issues/71)) ([9080355](https://github.com/sergiught/openfga-cli/commit/908035536445bd91a8f5ac838b26b10368dfda54))
* **tuples:** stream read output, add --output-file and changelog cursors ([#94](https://github.com/sergiught/openfga-cli/issues/94)) ([9119ec7](https://github.com/sergiught/openfga-cli/commit/9119ec792b7e33b23d3277b08cfbf7d1d8faad33))
* **version:** report the embedded OpenFGA server version ([#55](https://github.com/sergiught/openfga-cli/issues/55)) ([dac7afd](https://github.com/sergiught/openfga-cli/commit/dac7afd827d0e6b75ea21cd38a92843066e84ee8))


### Bug fixes

* **api:** apply --jq to ofga api responses ([#104](https://github.com/sergiught/openfga-cli/issues/104)) ([3d89988](https://github.com/sergiught/openfga-cli/commit/3d89988e8778835cc1fcabf65270cefcc24fd1e4))
* **assertions:** reject unknown fields in assertion files ([#101](https://github.com/sergiught/openfga-cli/issues/101)) ([feb7402](https://github.com/sergiught/openfga-cli/commit/feb7402d3b63048757455dae4f15061df06d40f5))
* **ci:** isolate keyring state so the test recipe is safe to run locally ([#79](https://github.com/sergiught/openfga-cli/issues/79)) ([b67c7d1](https://github.com/sergiught/openfga-cli/commit/b67c7d15df2d37ff6489285b3b1528e76d5b7c70))
* **cli:** correct misleading version label and close sanitization gaps ([#90](https://github.com/sergiught/openfga-cli/issues/90)) ([261f590](https://github.com/sergiught/openfga-cli/commit/261f590a2421b65632973a4226a97421cea6afc7))
* **client:** retry 5xx only on idempotent requests ([#61](https://github.com/sergiught/openfga-cli/issues/61)) ([e50b751](https://github.com/sergiught/openfga-cli/commit/e50b7512d650aa276ab032bb4bd8c7dc91121cad))
* **client:** validate the store ID only when a command needs one ([#105](https://github.com/sergiught/openfga-cli/issues/105)) ([cbc3e77](https://github.com/sergiught/openfga-cli/commit/cbc3e777800829503de5c5095709ffb78cde4df2))
* **clierr:** classify usage errors structurally instead of by substring ([#63](https://github.com/sergiught/openfga-cli/issues/63)) ([1042129](https://github.com/sergiught/openfga-cli/commit/104212985780531ef7a47f37f50d5f0eb34760c8))
* **cli:** handle SIGTERM gracefully and report partial commits on cancel ([#62](https://github.com/sergiught/openfga-cli/issues/62)) ([6e0e3f2](https://github.com/sergiught/openfga-cli/commit/6e0e3f2133ccec4ef76874206e6072ce0786a993))
* **cli:** honor grouped and negated debug shorthands ([#108](https://github.com/sergiught/openfga-cli/issues/108)) ([2af17f8](https://github.com/sergiught/openfga-cli/commit/2af17f8a568c98f203079b903d9f897b8184a1d4))
* **cli:** redact gateway credentials in debug traces ([#103](https://github.com/sergiught/openfga-cli/issues/103)) ([174254d](https://github.com/sergiught/openfga-cli/commit/174254dc2b5087310c36e38836aed042abd820f0))
* **cli:** report invalid flag values as usage errors ([#106](https://github.com/sergiught/openfga-cli/issues/106)) ([b1e03c8](https://github.com/sergiught/openfga-cli/commit/b1e03c807b26038edf75f717a190d34edec59109))
* **cli:** write output files atomically ([#99](https://github.com/sergiught/openfga-cli/issues/99)) ([f4457f2](https://github.com/sergiught/openfga-cli/commit/f4457f284b3bd7df993815757f16dbcf337d672e))
* **config:** warn on every command when the config file is corrupt ([#59](https://github.com/sergiught/openfga-cli/issues/59)) ([fdf3743](https://github.com/sergiught/openfga-cli/commit/fdf37435e60116898e5c11d2946bcfa3ffe2e840))
* **playground:** cancel superseded requests instead of letting them run out ([#68](https://github.com/sergiught/openfga-cli/issues/68)) ([cb9e304](https://github.com/sergiught/openfga-cli/commit/cb9e3041f58264cd3c5b5bf0e455cbcbecf0d7c2))
* **playground:** changes pane shows latest activity and refreshes after writes ([#60](https://github.com/sergiught/openfga-cli/issues/60)) ([bdcfbae](https://github.com/sergiught/openfga-cli/commit/bdcfbaef32a93503efb1ad5af9f2fa429e96138c))
* **playground:** correct mouse hit-testing for lists and wrapped tabs ([#102](https://github.com/sergiught/openfga-cli/issues/102)) ([b7f29cf](https://github.com/sergiught/openfga-cli/commit/b7f29cf72c1bbe5d5d24cdd0a8669e57c0879b59))
* **playground:** hoist enterQueryEdit out of its value-receiver returns ([#89](https://github.com/sergiught/openfga-cli/issues/89)) ([1026c95](https://github.com/sergiught/openfga-cli/commit/1026c95ee7cd68bae3d029fce5b3d9b9221f823d))
* **playground:** input robustness — focus preservation, modal wheel gating, defined eval order ([#65](https://github.com/sergiught/openfga-cli/issues/65)) ([3e3e6ea](https://github.com/sergiught/openfga-cli/commit/3e3e6ea421fce14a2b248698055d2242fdf701c5))
* **playground:** redraw after the terminal clears the screen behind us ([#84](https://github.com/sergiught/openfga-cli/issues/84)) ([935a342](https://github.com/sergiught/openfga-cli/commit/935a342598f4d066f4ee53767be8a68e0d98f9df))
* **playground:** stop printing ? on every nav tab without a Nerd Font ([#86](https://github.com/sergiught/openfga-cli/issues/86)) ([8a5fd17](https://github.com/sergiught/openfga-cli/commit/8a5fd172f5d6899a8a147ac48ad2ec57c4c9ce11))
* **profiles:** OAuth field auto-switch and env-aware active marker ([#64](https://github.com/sergiught/openfga-cli/issues/64)) ([4e25493](https://github.com/sergiught/openfga-cli/commit/4e25493e2eac083aa69d3fe4b30465f5ad4f204a))
* **query:** batch-check works past 50 checks and surfaces per-item errors ([#57](https://github.com/sergiught/openfga-cli/issues/57)) ([b900087](https://github.com/sergiught/openfga-cli/commit/b9000873e801009757c7c77530d860fff17e0cb1))
* **stores:** create --use honors profile overrides and reports save failures ([#58](https://github.com/sergiught/openfga-cli/issues/58)) ([8579611](https://github.com/sergiught/openfga-cli/commit/857961197695fb1e0e276a1ebd3145b0db97ccfd))
* **test:** isolate config in the tests [#62](https://github.com/sergiught/openfga-cli/issues/62) and [#69](https://github.com/sergiught/openfga-cli/issues/69) reintroduced ([#77](https://github.com/sergiught/openfga-cli/issues/77)) ([7cc3126](https://github.com/sergiught/openfga-cli/commit/7cc3126d6ce016e89fec185752a6faf0aefe06d5))
* **test:** repair main — staticcheck-on-tests and macOS config isolation ([#76](https://github.com/sergiught/openfga-cli/issues/76)) ([86bb63e](https://github.com/sergiught/openfga-cli/commit/86bb63e552a13f1bf987f19cb2dfe111f63ac601))
* **tuples:** advance the changelog cursor on exact page boundaries ([#100](https://github.com/sergiught/openfga-cli/issues/100)) ([32dc572](https://github.com/sergiught/openfga-cli/commit/32dc572e501b30f2d6a27c40f2924aedcd296703))
* **tuples:** reject bulk-only flags on single-tuple writes ([#107](https://github.com/sergiught/openfga-cli/issues/107)) ([38d698a](https://github.com/sergiught/openfga-cli/commit/38d698ad276f51b4a27d4c5c5471e87bc4e927b9))
* **tuples:** support ABAC conditions and reject unknown bulk-file fields ([#56](https://github.com/sergiught/openfga-cli/issues/56)) ([9ee3126](https://github.com/sergiught/openfga-cli/commit/9ee312686a0b0310cecc9fad0ebb59e1a34c79b5))


### Tests

* **playground:** stop waiting on a 12s toast timer ([#95](https://github.com/sergiught/openfga-cli/issues/95)) ([0888a4c](https://github.com/sergiught/openfga-cli/commit/0888a4c1930816829890ac9697f6a87df50347b6))
* **tuple,assertions:** cover the bulk write path and the assertion runner ([#69](https://github.com/sergiught/openfga-cli/issues/69)) ([2e9452b](https://github.com/sergiught/openfga-cli/commit/2e9452bf0d5455a07a3c5858f5bd348e70b7258b))


### Documentation

* correct the --jq store example and document test exit codes ([#112](https://github.com/sergiught/openfga-cli/issues/112)) ([8871e19](https://github.com/sergiught/openfga-cli/commit/8871e193c621508916cfccf1386f1833bd6e7034))
* restructure README into docs/guide and add a command GIF gallery ([#46](https://github.com/sergiught/openfga-cli/issues/46)) ([0b51e29](https://github.com/sergiught/openfga-cli/commit/0b51e29ba7bcdf7bb64811a2bb179882e2f32ffe))

## [0.266.0](https://github.com/sergiught/openfga-cli/compare/v0.265.1...v0.266.0) (2026-07-21)


### Features

* **cli:** shared output, style & exit-code helpers for test tooling ([#34](https://github.com/sergiught/openfga-cli/issues/34)) ([0daf94f](https://github.com/sergiught/openfga-cli/commit/0daf94fff6ae1b5abbe2ac4174be25d638dfd572))
* **fga:** expose resolution trace for explainability ([#35](https://github.com/sergiught/openfga-cli/issues/35)) ([2848435](https://github.com/sergiught/openfga-cli/commit/2848435e0f81f5ae4b02959938568aa509a27ef9))
* **init:** replace prompts with a guided bubbletea tour ([#29](https://github.com/sergiught/openfga-cli/issues/29)) ([cec15c9](https://github.com/sergiught/openfga-cli/commit/cec15c927f2f43a1b6b554447a3e068ee57328b5))
* **model:** add `model test` command + example workspace ([#38](https://github.com/sergiught/openfga-cli/issues/38)) ([b1aa14f](https://github.com/sergiught/openfga-cli/commit/b1aa14fae81539e78a7fb792888dc4d48d861a79))
* **model:** show DSL by default for get and latest ([#31](https://github.com/sergiught/openfga-cli/issues/31)) ([069309d](https://github.com/sergiught/openfga-cli/commit/069309dcd3d46e276155041018dd3f7d183ed5ff))
* **modeltest:** authorization-model test engine ([#36](https://github.com/sergiught/openfga-cli/issues/36)) ([c7e7327](https://github.com/sergiught/openfga-cli/commit/c7e732714bc8836a4632ab094dec3552415c0e2a))
* **playground:** click to toggle full tree / ACL path in the resolution view ([#43](https://github.com/sergiught/openfga-cli/issues/43)) ([5056f65](https://github.com/sergiught/openfga-cli/commit/5056f65c90ca34a5a43d08bf60f95eed4b1fd4fd))
* **playground:** explore model-test results in the TUI ([#37](https://github.com/sergiught/openfga-cli/issues/37)) ([a5dba81](https://github.com/sergiught/openfga-cli/commit/a5dba8169446ae75761a6d046ac6ef630440e2bd))


### Bug fixes

* **model:** harden model test reliability and DX ([#42](https://github.com/sergiught/openfga-cli/issues/42)) ([5e03b99](https://github.com/sergiught/openfga-cli/commit/5e03b998793bc0614127fe5166a855546a2dd868))
* **playground:** add OAuth scopes field to client-credentials profile form ([#32](https://github.com/sergiught/openfga-cli/issues/32)) ([49f74ad](https://github.com/sergiught/openfga-cli/commit/49f74adc103fefdf26a56b3fc169ee3143e53655))

## [0.265.1](https://github.com/sergiught/openfga-cli/compare/v0.265.0...v0.265.1) (2026-07-18)


### Bug fixes

* **release:** sign checksums with cosign v3 bundle format ([#26](https://github.com/sergiught/openfga-cli/issues/26)) ([1833685](https://github.com/sergiught/openfga-cli/commit/1833685b9f95a759d6adebea21ed6d1ad4172af3))

## [0.265.0](https://github.com/sergiught/openfga-cli/compare/v0.264.0...v0.265.0) (2026-07-18)


### Features

* **config:** advise when env credentials are ignored or incomplete ([#17](https://github.com/sergiught/openfga-cli/issues/17)) ([ceedd3e](https://github.com/sergiught/openfga-cli/commit/ceedd3ef41432e9e65689d828f8e455152d79ad4))
* **fga:** weighted-graph resolution-cost heatmap on model graph views ([#23](https://github.com/sergiught/openfga-cli/issues/23)) ([a4e22de](https://github.com/sergiught/openfga-cli/commit/a4e22de19b1b279edd5c75e5219f5785479f5077))
* **query:** what-if flags on list-objects/list-users; fix exit codes and output ([#15](https://github.com/sergiught/openfga-cli/issues/15)) ([32da485](https://github.com/sergiught/openfga-cli/commit/32da485b3f0e1ec4bfdae3be13cb5e8042a9aba4))
* **tui:** warn when unauthorized to manage stores; fix filter and pin issues ([#18](https://github.com/sergiught/openfga-cli/issues/18)) ([fe34bf2](https://github.com/sergiught/openfga-cli/commit/fe34bf2df0043c2b8f4069c63fa181507fa2ff39))
* **tui:** weighted-graph view of the authorization model (toggle with v) ([#24](https://github.com/sergiught/openfga-cli/issues/24)) ([2d92c73](https://github.com/sergiught/openfga-cli/commit/2d92c73c156b8460aef71af2f4a2da50e8a4bc7d))


### Bug fixes

* **clierr:** diagnose OAuth token-endpoint failures correctly ([#14](https://github.com/sergiught/openfga-cli/issues/14)) ([cdc1dd2](https://github.com/sergiught/openfga-cli/commit/cdc1dd2557b1de6fe7746a53160ec533112be299))
* **cli:** restore unknown-command diagnosis and reject an unknown --theme ([#13](https://github.com/sergiught/openfga-cli/issues/13)) ([96df988](https://github.com/sergiught/openfga-cli/commit/96df98831380751d44ae13a417c3c687af38da67))
* **config:** explain a locked OS keyring instead of leaking the D-Bus error ([#25](https://github.com/sergiught/openfga-cli/issues/25)) ([57f301f](https://github.com/sergiught/openfga-cli/commit/57f301f157874c0e6059e813bebaa4adfe5d2c44))
* **output:** consistent --plain timestamps, glyphs, and count footers ([#16](https://github.com/sergiught/openfga-cli/issues/16)) ([fb9025e](https://github.com/sergiught/openfga-cli/commit/fb9025eb0fc6422a5349649273baa9e0bae4cc81))


### Documentation

* document the playground subcommand and cleanup-credentials --purge ([#19](https://github.com/sergiught/openfga-cli/issues/19)) ([cebc9c9](https://github.com/sergiught/openfga-cli/commit/cebc9c9bc50ac49fe2fe2aaf89c61379154b9dcf))

## [0.264.0](https://github.com/sergiught/openfga-cli/compare/v0.263.1...v0.264.0) (2026-07-17)


### Features

* **profiles:** pin store_id and model_id on a profile from the TUI form and init ([#11](https://github.com/sergiught/openfga-cli/issues/11)) ([c5e4413](https://github.com/sergiught/openfga-cli/commit/c5e441303bae0199f9cc47ab0db8363764269439))

## [0.263.1](https://github.com/sergiught/openfga-cli/compare/v0.263.0...v0.263.1) (2026-07-17)


### Bug fixes

* **release:** use .Env for the Homebrew tap token ([b251d5b](https://github.com/sergiught/openfga-cli/commit/b251d5b46bddea1f5d775793134f033be0567f32))

## 0.263.0 (2026-07-17)


### ⚠ BREAKING CHANGES

* **cli:** --store and --model are no longer accepted; use --store-id and --model-id instead.

### Features

* **apilog:** add Entry type and ring-buffer Recorder ([9bc7082](https://github.com/sergiught/openfga-cli/commit/9bc70828fcce920f65700a6326ec65ad96659e71))
* **apilog:** capture bodies, redact auth, cap size in Transport ([a1ca36b](https://github.com/sergiught/openfga-cli/commit/a1ca36bbc099d1a9062b0fd1d9f67f62930e1abf))
* **cli:** add `api` raw-request command; drop --api-url/--token; rename store→stores, tuple→tuples ([46a9d95](https://github.com/sergiught/openfga-cli/commit/46a9d95582b40e9e6507a378f8131bbc97398f82))
* **cli:** consistent commands, groups error on typos, -o/--output ([74746a8](https://github.com/sergiught/openfga-cli/commit/74746a8d8251f4555f99537316119e7b8bee1cd7))
* **client:** add WithCapture option to record requests ([5c48527](https://github.com/sergiught/openfga-cli/commit/5c485271e10dd7f7322bc401c2a23c927e3b44e2))
* **client:** default to higher consistency for reads ([c8f9d9b](https://github.com/sergiught/openfga-cli/commit/c8f9d9b6bcf86564724a0c32e4ec9cc42fb1d9b8))
* **client:** load the private_key_jwt PEM from keyring or key_file ([a4a969a](https://github.com/sergiught/openfga-cli/commit/a4a969a666c671bf828e20ff035e018ced67b302))
* **cli:** make bare ofga the sole TUI entry point; gradient help banner ([7c77882](https://github.com/sergiught/openfga-cli/commit/7c778823f90322abcd937e9da5fbe34d6fa35f9e))
* **cli:** render help usage/examples as raised terminal blocks with a $ prompt ([dd53aa2](https://github.com/sergiught/openfga-cli/commit/dd53aa2491e42d447ceb6837d2bfc5f98db83659))
* **cli:** standardize store and model ID flags ([df7204a](https://github.com/sergiught/openfga-cli/commit/df7204a87f7c3389b19ee5dae3c93b7c43e500db))
* **cli:** stderr for status lines, bulk --file tuple writes ([b34fa56](https://github.com/sergiught/openfga-cli/commit/b34fa566b11b2a7e16ae2ebb5dc43900e315e0f1))
* **cli:** styled --help (chip section headers, aligned columns) in theme colors ([c7c36b6](https://github.com/sergiught/openfga-cli/commit/c7c36b684f916d2dff237ce4c787e1ae9121cac4))
* **cli:** version subcommand, TTY guard, theme command, query/tuple flags, examples ([2cf4811](https://github.com/sergiught/openfga-cli/commit/2cf4811ae213c5c44ebdd886d268588fed9f6acd))
* **completion:** dynamic shell completion for profiles, stores and models ([35f02e4](https://github.com/sergiught/openfga-cli/commit/35f02e49c0a1c1e9cc98802bdc03f457e4f93433))
* **config,client:** profile auth methods; rename `context`→`profiles` ([7a9df1e](https://github.com/sergiught/openfga-cli/commit/7a9df1ec6b1d849c85f26dfdb6ed10cad5bb0334))
* **config:** add keyring secret helpers and private_key field ([124084a](https://github.com/sergiught/openfga-cli/commit/124084ad366100f19fddc8a72e420bb7d08915bc))
* **config:** discoverability, env parity, validation and safer loading ([4e74c99](https://github.com/sergiught/openfga-cli/commit/4e74c9900dfd8a7a11cf2b5a01d3db657c3837a6))
* **config:** env secrets, config override, friendly auth, safer set ([77266cf](https://github.com/sergiught/openfga-cli/commit/77266cf05922298196c176c07ac865a32aec16cd))
* **config:** resolve secrets from the keyring; clean up on remove ([e13fdc0](https://github.com/sergiught/openfga-cli/commit/e13fdc0365c6e1b231b909ead5646eea2da55d2e))
* **config:** store secrets in the OS keyring on save ([83c0948](https://github.com/sergiught/openfga-cli/commit/83c0948d3011efe9598c24fac521d6ba1e53cbb0))
* Crush-style block wordmark hero on splash + compact sidebar logo; Aurora-themed forms; splash dismisses on keypress ([6a9d561](https://github.com/sergiught/openfga-cli/commit/6a9d5616eddbc0c3a9c5d4ac9b935d27da0f8f6c))
* **dsl:** ANTLR-lexer syntax highlighting for DSL text ([0243f36](https://github.com/sergiught/openfga-cli/commit/0243f36fbed01694c8e0c184252df592ff2f535b))
* **dsl:** per-rune Cells primitive; rebuild Highlight on it ([1a1dc8b](https://github.com/sergiught/openfga-cli/commit/1a1dc8b2a4391d3b3899f94f2ed01ced9d18e848))
* **dsl:** role-based syntax colors (type/relation names, dimmed comments) ([f02d019](https://github.com/sergiught/openfga-cli/commit/f02d01937d8b7d701b1fd3d040e8e2fec99441f5))
* **dsl:** syntax-error diagnostics via openfga/language parser ([cd7c234](https://github.com/sergiught/openfga-cli/commit/cd7c23446f073e95e0c8967c6ed9d525d428c373))
* **dsl:** undefined-type diagnostics ([25eb125](https://github.com/sergiught/openfga-cli/commit/25eb125f47084f402c0c24bf88e0f95745798db5))
* **dx:** harden secrets and fix CLI/output/TUI correctness bugs ([8604bf5](https://github.com/sergiught/openfga-cli/commit/8604bf5645abdaf5df870b314bb723dbb55ffff0))
* **errors:** humanize network failures, add typed exit codes and a request timeout ([1f1a318](https://github.com/sergiught/openfga-cli/commit/1f1a3187cf3339702cc8f5e6954410480a9132ae))
* **errors:** show usage on misuse, validate tuples early, add fix-it hints ([1a27086](https://github.com/sergiught/openfga-cli/commit/1a27086857393031cdc2d82860f2aaf12fa95810))
* **fga:** bundle converging graph edges onto shared trunks; lift diagram row-width cap ([0150d37](https://github.com/sergiught/openfga-cli/commit/0150d378da9e2708d203b8dcd277b5a07477bf5f))
* **field:** add a toggle field; Enter advances between fields ([d235af6](https://github.com/sergiught/openfga-cli/commit/d235af60541694e74d7433645b24faa97c1b20c8))
* **field:** highlight the focused form row; flatten the dialog ([8c7df98](https://github.com/sergiught/openfga-cli/commit/8c7df98c2c28bc64039c494ea8620147ed3d7f3b))
* **install:** add verified release installer ([9d9e029](https://github.com/sergiught/openfga-cli/commit/9d9e029251c2ed16babd16d11572b2443ee815e3))
* **logo:** kerned 4-row slab wordmark that fits every sidebar width ([83a2ae5](https://github.com/sergiught/openfga-cli/commit/83a2ae5376b77893a802d416e1b5d60884e9f344))
* **logo:** real OpenFGA mark as embedded-bitmap half-block art ([49d56d4](https://github.com/sergiught/openfga-cli/commit/49d56d48574e0d7410e845a26d8197d70753b84d))
* **logo:** stacked OPENFGA block wordmark renderer with gradient + shimmer ([210af2b](https://github.com/sergiught/openfga-cli/commit/210af2b4ff8787d63228e68fb2def61b604db170))
* **model:** accept .fga DSL input in model write ([3d0c0b3](https://github.com/sergiught/openfga-cli/commit/3d0c0b3e0828ccf3f900e6e4f66579eabb8464cb))
* **onboarding:** add `ofga init` and OAuth flags on `profiles add` ([7079036](https://github.com/sergiught/openfga-cli/commit/7079036b5b0ca15d6fd15cfe468947390b849208))
* **output:** add --yaml output alias ([229faa9](https://github.com/sergiught/openfga-cli/commit/229faa9f0d027b4ef2e35198039bfe2ba1a37f65))
* **output:** add -o yaml output format ([6b15ca6](https://github.com/sergiught/openfga-cli/commit/6b15ca6f9e2f30df2e37287c413c14d1208a09dd))
* **output:** consistent JSON contract for mutations, queries and version ([419b2ab](https://github.com/sergiught/openfga-cli/commit/419b2abf049c86d9878e940648f0efb382aa6e8a))
* **output:** themed CLI output — status dots, framed tables ([3c73f53](https://github.com/sergiught/openfga-cli/commit/3c73f539d5984db7c2974c106a707b1fe3825188))
* **playground:** ABAC conditions & contextual tuples; per-section footer counts ([ce8e291](https://github.com/sergiught/openfga-cli/commit/ce8e2912f2de43edaf0474e426a754f43764f229))
* **playground:** add API Logs keybindings ([b61c453](https://github.com/sergiught/openfga-cli/commit/b61c453f6034665a1cc869cdc461eec683ef28da))
* **playground:** add list-relations query mode ([a91a8c8](https://github.com/sergiught/openfga-cli/commit/a91a8c82ae389e731df9fee47169798443ddf1d5))
* **playground:** add the collapsed "ACL path" view to the resolution ([7ea8ba5](https://github.com/sergiught/openfga-cli/commit/7ea8ba5fc1dddf2699aca18f407a2e858f2df8de))
* **playground:** always show assertion count badge (0 included); autoload assertions ([60bc442](https://github.com/sergiught/openfga-cli/commit/60bc442f85e22d03ea2f5f58712bf0f2e830c0e6))
* **playground:** ambient gradient drift on wordmark and active pill ([6ab1571](https://github.com/sergiught/openfga-cli/commit/6ab157114dc727f39ae560139f407c08aeb4af0e))
* **playground:** API Logs footer/help keys, mouse-wheel scroll, aligned URL header ([9ed31d8](https://github.com/sergiught/openfga-cli/commit/9ed31d8bcd37f6068edb6eacd7f7f2c93fba0917))
* **playground:** API URL header, path-only detail, j/k body scroll, request count badge ([dcca528](https://github.com/sergiught/openfga-cli/commit/dcca52837c02a3952292dc262f9a42ee6efce29f))
* **playground:** arrow-key section navigation; graph pans via shift+arrows and hjkl ([ce26e4e](https://github.com/sergiught/openfga-cli/commit/ce26e4e6c91f92f7bba9793b1602082045d242d4))
* **playground:** assertions master-detail split with condition/context detail ([f47d03e](https://github.com/sergiught/openfga-cli/commit/f47d03e9cd1ff603d556e0680468db5ea962af3d))
* **playground:** Check resolution tree (Expand) in the Query panel ([b95f645](https://github.com/sergiught/openfga-cli/commit/b95f6455938f43f23c50516d93fd6b7459794cd7))
* **playground:** concrete placeholder examples for context, contextual tuples & condition ([157c22b](https://github.com/sergiught/openfga-cli/commit/157c22b74dae683c20342bd4f7fc9775339d2ee1))
* **playground:** ctrl+r opens a check's resolution from the query editor ([b35f704](https://github.com/sergiught/openfga-cli/commit/b35f70445b6db86678f36517dc3857033bdb3146))
* **playground:** delete a store from the Stores tab (with confirmation) ([159d78f](https://github.com/sergiught/openfga-cli/commit/159d78fedaf20fa82d4645c53b107c6b25e6c504))
* **playground:** descriptive footer key hints (n add, / filter, t run all, …) ([7fea154](https://github.com/sergiught/openfga-cli/commit/7fea154e02ac3609ae2765e8fc786c36983fe4bb))
* **playground:** DSL model editor — author and apply authorization models in the TUI ([21ef2bf](https://github.com/sergiught/openfga-cli/commit/21ef2bf39aae893de51f48b5a8bdfe4a9af74fca))
* **playground:** flag undefined types live when the DSL parses ([4c98347](https://github.com/sergiught/openfga-cli/commit/4c983477571f87002e5178ec882e59b5555e63de))
* **playground:** flat query sections, de-boxed previews, inline empty states, brand version ([5a5c83f](https://github.com/sergiught/openfga-cli/commit/5a5c83fd71ff86d8a6016dc13399ce6794a442aa))
* **playground:** gate query context/contextual tuples behind a toggle ([6d4c810](https://github.com/sergiught/openfga-cli/commit/6d4c810aa0f7ddd28308406cd524f8519293bceb))
* **playground:** highlight the granting path; open it from assertions ([221b327](https://github.com/sergiught/openfga-cli/commit/221b3279dcaf031cc51faea5966c39fe9cd04a9a))
* **playground:** label Stores add shortcut "add" (was "new") ([ca0f530](https://github.com/sergiught/openfga-cli/commit/ca0f53051a1ce0895079007685c7c43f33213b12))
* **playground:** make API log detail tabs clickable ([7e71a3b](https://github.com/sergiught/openfga-cli/commit/7e71a3b903c9df6c0445dede4a490c4fc048c590))
* **playground:** manage assertions (add / edit / delete / run) ([0462c53](https://github.com/sergiught/openfga-cli/commit/0462c531929bbb16ae6c13a274008f62491e6acc))
* **playground:** master-detail previews for stores, tuples, and changes ([1086307](https://github.com/sergiught/openfga-cli/commit/10863078b0de807554f434d32226082eee4be456))
* **playground:** migrate to bubbletea v2 + bespoke field forms; drop huh ([6300f61](https://github.com/sergiught/openfga-cli/commit/6300f61c6f986f2d341b64eb5aec02010ce43bdb))
* **playground:** minimal ctrl+k command palette overlay ([55ffff9](https://github.com/sergiught/openfga-cli/commit/55ffff9e48e07e10fc7d9bc19df086a194d1818c))
* **playground:** pin query input to a bottom rounded box with mode chip ([e26dc21](https://github.com/sergiught/openfga-cli/commit/e26dc214964416cb51789779ff3b2b7c34e7421e))
* **playground:** profiles tab, config auto-persist, auth forms, resolution view ([c929e34](https://github.com/sergiught/openfga-cli/commit/c929e34805636ac9b565064b224143fedf759587))
* **playground:** query dashboard with verdict card and rerunnable history strip ([fe37283](https://github.com/sergiught/openfga-cli/commit/fe372831558170208db57817b4acbd9159eb64a8))
* **playground:** recompute DSL diagnostics on every editor edit ([565a3cd](https://github.com/sergiught/openfga-cli/commit/565a3cd33833d48213538f32e3d3e28540e20f0d))
* **playground:** register API Logs section and wire recorder ([759daf0](https://github.com/sergiught/openfga-cli/commit/759daf04cba0145c09babb420eb478a3f97e604a))
* **playground:** remove the Settings theme switcher; Aurora is the fixed theme ([9c89f01](https://github.com/sergiught/openfga-cli/commit/9c89f011985f1e795af1f4ec72fc52e81988497d))
* **playground:** render API Logs list detail panes ([e009d33](https://github.com/sergiught/openfga-cli/commit/e009d3353495e03f681303758051cb6b0949ea8f))
* **playground:** render forms and model picker as centered overlays ([52e0302](https://github.com/sergiught/openfga-cli/commit/52e0302fb3b6400e1df515e4938999cf37db0779))
* **playground:** render through the sidebar shell + splash screen ([a822434](https://github.com/sergiught/openfga-cli/commit/a822434192dcec7d090c4f058febdde69f1646ad))
* **playground:** resolve tuple-to-userset branches in the granting path ([0e65f5d](https://github.com/sergiught/openfga-cli/commit/0e65f5d9355b9261d6cc71d900f9cdcbfe5a2a4a))
* **playground:** scroll API Logs detail/URL and style the status line ([7701117](https://github.com/sergiught/openfga-cli/commit/7701117130fea1f448af851d54f04e2dcdfdd518))
* **playground:** sidebar count badges for Profiles, Stores and Assertions ([fbf0880](https://github.com/sergiught/openfga-cli/commit/fbf0880c55027b2274a48be8f09aac668f8ed3d1))
* **playground:** single syntax-colored DSL editor pane; drop split preview ([60a394b](https://github.com/sergiught/openfga-cli/commit/60a394b2715f078e6b84e7ac1a04fa45cc416b74))
* **playground:** single-line list formatting in compact mode ([90a5f84](https://github.com/sergiught/openfga-cli/commit/90a5f84431deaf7ca93f92a19d2619fb680887df))
* **playground:** soft-wrap the API Logs detail body ([96d399b](https://github.com/sergiught/openfga-cli/commit/96d399b9e635ec84ca1a62dfef4609b330719d4d))
* **playground:** splash gradient shimmer with spring rise; self-stopping ticker ([a1ac30f](https://github.com/sergiught/openfga-cli/commit/a1ac30f31d5cf4188abdbad3e9dc954bef6191d7))
* **playground:** splashless spring entrance replaces the gate screen ([3c83fc2](https://github.com/sergiught/openfga-cli/commit/3c83fc26d239f5059d6730533af6d1b8a57d954f))
* **playground:** split DSL editor with live highlight preview and diagnostics ([8d8bce1](https://github.com/sergiught/openfga-cli/commit/8d8bce1f1c0256cd56762749ef7699489a6a645e))
* **playground:** tabbed API Logs detail, wider list, no latency column ([73013cb](https://github.com/sergiught/openfga-cli/commit/73013cb15723c8480221c07f1ada86ebf39a6186))
* **playground:** tidy API Logs detail spacing, scrolling, and list rows ([e65bdc2](https://github.com/sergiught/openfga-cli/commit/e65bdc2b857f366395d95085b9b4eacbef772b66))
* **playground:** toast chips + breathing connection dot ([7ba1e1f](https://github.com/sergiught/openfga-cli/commit/7ba1e1f3f2ca71411c0c2b9069ca71a3b7ad6902))
* **playground:** two-frame materialize transition between sections ([1ee419a](https://github.com/sergiught/openfga-cli/commit/1ee419a6c378c5a3a44d1a62664ed09690196969))
* **playground:** use 'a' to add on Profiles and Stores (was 'n') ([84d2f07](https://github.com/sergiught/openfga-cli/commit/84d2f077ea635d0655bd6c2912039ff5bff26df3))
* **playground:** v toggles compact full-width list view ([f7a6a00](https://github.com/sergiught/openfga-cli/commit/f7a6a0051dae9f5a3e21f2c26b8e2270ae65241a))
* **profiles:** add cleanup-credentials --purge to wipe orphaned keyring entries (AUTH-10) ([d1cf026](https://github.com/sergiught/openfga-cli/commit/d1cf026bd614067a36b057c6bd98baecdf68eacb))
* **profiles:** add private_key secret, stored in the keyring ([1bba1f9](https://github.com/sergiught/openfga-cli/commit/1bba1f92e258f8a014b14ad1bdb9934aedf59397))
* **safety:** confirm destructive commands and add --dry-run ([4465276](https://github.com/sergiught/openfga-cli/commit/44652768e9659a4a9ed00597dd6af88b993c4c3f))
* **shell:** block wordmark in sidebar, centered empty states, cleaner query (no double border), fix nav background marks ([6208663](https://github.com/sergiught/openfga-cli/commit/6208663da9f5a686bd8b7e0c959a5fe9126fb372))
* **shell:** centered dialog box and ANSI-aware overlay compositor ([026963e](https://github.com/sergiught/openfga-cli/commit/026963e583d96f9be2bdc3893a98a49a9e83c42e))
* **shell:** filled title bar + gradient underline, powerline chips, violet dialogs, magenta selection, drift/entrance plumbing ([31da1a6](https://github.com/sergiught/openfga-cli/commit/31da1a661f4325513255d216a65509bb45c313f8))
* **shell:** flat canvas — header-rule main pane, hatch-banded brand block, quiet status, no panel fills ([41c6ee2](https://github.com/sergiught/openfga-cli/commit/41c6ee2d6a8966648cc0b02eaaed5dc0bc3cb7a3))
* **shell:** frame main pane in a rounded panel on a cohesive base; fix list row width ([d6ebf0a](https://github.com/sergiught/openfga-cli/commit/d6ebf0ac9607458781e02ac909b3cdf37274e752))
* **shell:** master-detail focus model for the playground ([726e1ac](https://github.com/sergiught/openfga-cli/commit/726e1ace125a301992a43385ed026dbd719d4189))
* **shell:** nav glyphs + gradient active pill; segmented status bar with keycaps ([602ec74](https://github.com/sergiught/openfga-cli/commit/602ec742d6e9059fd9ec4d57ef4639983086f666))
* **shell:** painted surfaces via lipgloss v2 canvas; dialog scrim+shadow; toast slot ([01986d4](https://github.com/sergiught/openfga-cli/commit/01986d42ac81d73ad2738d0d64060d6f07f1a1bb))
* **shell:** render the real OpenFGA mark in the sidebar; rebrand to OpenFGA CLI ([bc6b15a](https://github.com/sergiught/openfga-cli/commit/bc6b15a77d156911f65db225f606b247dfd57b32))
* **shell:** sidebar + main + status bar layout with collapse ([740366e](https://github.com/sergiught/openfga-cli/commit/740366e1f0db967a343df4433c221f9e084b1b4d))
* **shell:** stacked OPENFGA wordmark in the sidebar; retire the bitmap mark; tagline brand line ([22ded0a](https://github.com/sergiught/openfga-cli/commit/22ded0a9fc4f8c2ae5f153683fdb0366585ab939))
* **style:** add per-rune Gradient renderer for the wordmark ([8cc8b81](https://github.com/sergiught/openfga-cli/commit/8cc8b813c6fbfd5c6c3c45707c97e829c6e946b2))
* **style:** add status-dot helpers ([223aad2](https://github.com/sergiught/openfga-cli/commit/223aad27b67eebe3899493da08c592933f5d9093))
* **style:** chip, keycap, and gradient-pill helpers ([045daf0](https://github.com/sergiught/openfga-cli/commit/045daf0211d3bac8c6e5f5a55393b4917fa59b6e))
* **style:** SectionHeader primitive; dim keycaps; retire GradientUnderline ([62723bd](https://github.com/sergiught/openfga-cli/commit/62723bd394efd061496d05ba31ef1e8117db3675))
* **theme:** add Aurora theme derived from OpenFGA brand gradient, make it default ([4d3df0b](https://github.com/sergiught/openfga-cli/commit/4d3df0bf59eb3b9f20cacce2aea658d69341d316))
* **theme:** migrate theme+style to lipgloss v2 color.Color; add surface tiers ([93b65a3](https://github.com/sergiught/openfga-cli/commit/93b65a331a73fb688e7694417e1e7f1aa365e8a9))
* **theme:** violet/magenta accent family, deeper surface contrast, phased gradient helpers ([32e256c](https://github.com/sergiught/openfga-cli/commit/32e256c0cb41ed01d76f5d1bf8c611026dc43398))
* **tui:** add a ? keybinding overlay ([e4de055](https://github.com/sergiught/openfga-cli/commit/e4de05594f69e5f18fb637a08e695aa4adbeb50a))
* **tui:** add a focus caret under the mono theme ([532d130](https://github.com/sergiught/openfga-cli/commit/532d130cc5acefa2e520c7d89627341b4ad7e5fd))
* **tui:** breadcrumb sub-modes and a compact tab strip when collapsed ([373e833](https://github.com/sergiught/openfga-cli/commit/373e8330950efccc3ae14864421e6fd83bee7f93))
* **tui:** confirm every delete through one modal, highlight the subject ([b8abeef](https://github.com/sergiught/openfga-cli/commit/b8abeef7b275c749741dcd0fd5f1e6bf4dbe1bb0))
* **tui:** ctrl+s submits forms; unify form errors into one modal ([f110b59](https://github.com/sergiught/openfga-cli/commit/f110b59498dc9156a3fb43cce4a9a5e69fff200c))
* **tui:** first-run CTAs, safer confirms, loading + cap feedback ([6ad0a75](https://github.com/sergiught/openfga-cli/commit/6ad0a75a9946ff3e0c5142ed1f1d059e2299988e))
* **tui:** flag truncated query output instead of dropping it silently ([210abc8](https://github.com/sergiught/openfga-cli/commit/210abc8e9d3a0e6fdeb620eabe9f90d5f9481433))
* **tui:** inline field validation on blur ([8cd1dff](https://github.com/sergiught/openfga-cli/commit/8cd1dffef6eaff510ab083d745feab5778681305))
* **tui:** mouse support — wheel scroll and click-to-navigate ([3f9dbc9](https://github.com/sergiught/openfga-cli/commit/3f9dbc969cbd15d11912826854e717362e570088))
* **tui:** richer mouse — buttons, list rows, chips, list scroll, click-away ([11236e3](https://github.com/sergiught/openfga-cli/commit/11236e3efb9c8c63fc293bcc17137872ec03f414))
* **tui:** show a loading spinner in empty stores/tuples/changes panes ([027ec37](https://github.com/sergiught/openfga-cli/commit/027ec37f4f41709ba513b8047205e55de0008526))
* **tui:** stack toasts, wrap text, linger longer on errors ([b84dfcd](https://github.com/sergiught/openfga-cli/commit/b84dfcd5b2cd31358b7639965ffa9ce3430de967))
* **ui/list:** add compact single-line mode to list wrapper ([cd3c43f](https://github.com/sergiught/openfga-cli/commit/cd3c43f18ae62f4afd72ecdab67b0a7ef5b25475))
* **ui:** bespoke themed field/form component to replace huh ([a04af8b](https://github.com/sergiught/openfga-cli/commit/a04af8b6b8a0cfc7e422b2cbddc7935ae4840204))
* **ui:** cycle-select form field + FocusIndex; profile nav icon; profile status chip ([5296979](https://github.com/sergiught/openfga-cli/commit/5296979eaf7e00929b907f6e37068ccb273371d4))
* **ui:** icon capability rungs (nerdfont/unicode/off) with config key ([3bcdf20](https://github.com/sergiught/openfga-cli/commit/3bcdf2060bf545edfae7822c010bacde8deb8617))
* **ui:** migrate layout/list/fga to charm.land v2 packages ([e3b1b9e](https://github.com/sergiught/openfga-cli/commit/e3b1b9e52e9ba818a52512328f2d986067120818))


### Bug fixes

* **apilog:** capture only OpenFGA API host so OAuth token fetches never leak ([deab462](https://github.com/sergiught/openfga-cli/commit/deab462e5a4d66719ac69b3bb30d093586e8a4ee))
* **apilog:** redact secret fields in captured request/response bodies ([f8e53ff](https://github.com/sergiught/openfga-cli/commit/f8e53ffdc2771c4c4c2c33672987940cae6dca57))
* **api:** read stdin only for a `-` body; expose error bodies as JSON ([87ed884](https://github.com/sergiught/openfga-cli/commit/87ed88466d6559abc12d1d29bb48be51216efa53))
* **auth:** isolate credentials and harden config persistence ([8d858b9](https://github.com/sergiught/openfga-cli/commit/8d858b9f64c0ab86b264026780ff492033e1fc34))
* **ci:** give the test job an OS keyring for secret-store e2e tests ([b98bf21](https://github.com/sergiught/openfga-cli/commit/b98bf210094efb8b8a69dfbbe7d56e175979d43a))
* classify bad-input errors as usage (exit 2) (OUT-22, OUT-23, CLI-25) ([af7afc9](https://github.com/sergiught/openfga-cli/commit/af7afc9d1fbab5fc32777a927ba11c03d2d4b791))
* **cli:** correct exit codes and JSON shape for scripting/CI ([94d9503](https://github.com/sergiught/openfga-cli/commit/94d95037c235f40b7f2dc6291ba469ceddf92f71))
* **cli:** correct exit codes, typo suggestions, forced color and icons ([cdcbb27](https://github.com/sergiught/openfga-cli/commit/cdcbb271e2abbf5c24f729488ca88d35ad48d51b))
* **cli:** diagnose a mistyped global flag before a subcommand path (CLI-27) ([bf24765](https://github.com/sergiught/openfga-cli/commit/bf247653e47e7bb3c2a20ad5e6ec787cec146ecc))
* **cli:** dry-run JSON, usage exit codes and friendly validation for commands ([c428f6d](https://github.com/sergiught/openfga-cli/commit/c428f6de98c8a45115c0a3fc19059cf1d441a755))
* **client:** warn on cleartext credentials sent to the OAuth token endpoint ([de29463](https://github.com/sergiught/openfga-cli/commit/de294638f08c5b1c61e555023b21912d51856355))
* **client:** warn on plaintext-http credentials and key/method mismatch ([60b6783](https://github.com/sergiught/openfga-cli/commit/60b6783b47851f2fdd60e1bc47021a357e4822f7))
* **clierr:** point an unreachable token endpoint at token_url, not api_url (OUT-24) ([a231bd2](https://github.com/sergiught/openfga-cli/commit/a231bd23d4ef297be93d8699d69ba517c9fef954))
* **cli:** harden automation, output, and I/O ([6d8936e](https://github.com/sergiught/openfga-cli/commit/6d8936ec1b5641a529b03f5e55ee15cbb18dd6fb))
* **cli:** honor FORCE_COLOR on the early config-load error path (CFG-27) ([19f2f0d](https://github.com/sergiught/openfga-cli/commit/19f2f0dd4cfc1665900f3f2367a9fc22bfe29ebb))
* **cli:** indent the root help banner to align with the sections ([fceddfd](https://github.com/sergiught/openfga-cli/commit/fceddfd86a3497ae485c3b82deef30ac8de9b658))
* **cli:** keep single-file go run working ([53fcced](https://github.com/sergiught/openfga-cli/commit/53fcced6bff3a53b849a56795be88e5b33b20818))
* **cli:** match crush help layout — bold headers + raised usage/examples block ([71ae88a](https://github.com/sergiught/openfga-cli/commit/71ae88aef425153c427b977e6dfa0b862cfdceb1))
* **cli:** resolve version banner, exit 130 on interrupt, colorize errors safely ([80f86d8](https://github.com/sergiught/openfga-cli/commit/80f86d86b4e9ddc671921d2b93ade5fba4755c4f))
* **cli:** stabilize scripting and automation contracts ([d7cb17d](https://github.com/sergiught/openfga-cli/commit/d7cb17d079157b0ea394e6d180734433997ce477))
* **config:** honor FORCE_COLOR/NO_COLOR conventions and fix icons warning ([7087fab](https://github.com/sergiught/openfga-cli/commit/7087fab17106323d0d739c430462aa614c051953))
* **config:** let env vars bypass the keyring in Resolve ([5372c6c](https://github.com/sergiught/openfga-cli/commit/5372c6c6b063179455937bf88b2c68fcfcbb995b))
* **config:** refuse to clobber an unreadable config; surface load errors ([f3c71d0](https://github.com/sergiught/openfga-cli/commit/f3c71d02c3dfb8af8cf7d57a36198409f88b3ed8))
* **dsl:** don't flag CEL identifiers in condition bodies as undefined types ([b47f25f](https://github.com/sergiught/openfga-cli/commit/b47f25fc4113c6df7d92b40806e55d81b6f2c43a))
* **icons:** correct Model glyph to U+E725; pin exact nav codepoints in test ([3887d62](https://github.com/sergiught/openfga-cli/commit/3887d625666716983e8d25aa166e12b26f250945))
* **icons:** move nav glyphs to Nerd-Font-v2-safe ranges; add powerline caps ([322b89e](https://github.com/sergiught/openfga-cli/commit/322b89e6d76e885362ef651455b3016657cd5e43))
* **list:** mint selection accent instead of off-theme pink ([8d2d3bb](https://github.com/sergiught/openfga-cli/commit/8d2d3bb6a08115d2fca16c8accd677295007d317))
* **logo:** keep smooth downsampling; cull sub-15% alpha bleed in the renderer ([78d0157](https://github.com/sergiught/openfga-cli/commit/78d0157b1800e2ef26c11fd07c18d9a40057b10b))
* **model:** report unknown subcommand, not unknown flag, when a typo carries a flag (CLI-26) ([4ce3e3c](https://github.com/sergiught/openfga-cli/commit/4ce3e3cfe0c92450103a00cd3c6308b1a0747d6b))
* **output:** honor --plain/-o table for model get and version (OUT-25, CLI-30) ([e0b8c01](https://github.com/sergiught/openfga-cli/commit/e0b8c01a22ea2b4d5a3dc28a81b77e67ca40812a))
* **output:** profile-aware writers restore NO_COLOR/pipe byte parity for classic CLI ([805f4fd](https://github.com/sergiught/openfga-cli/commit/805f4fdc0cb86b98ee7011aeda078a2d23ca0549))
* **output:** resolve build version in `version --json` ([b8bada2](https://github.com/sergiught/openfga-cli/commit/b8bada25333937e34d6a0777cbb99990e186f2f0))
* **output:** treat a closed pipe on -o yaml as a clean short read (OUT-21) ([096dce2](https://github.com/sergiught/openfga-cli/commit/096dce22fe4ab4cb8d3bb2cb2f67d227ecc1f025))
* **playground:** advertise the / filter with a hint and placeholder ([64dda9f](https://github.com/sergiught/openfga-cli/commit/64dda9f695ea992cfc59a890586b343b31e20b1a))
* **playground:** align API log status column ([96e1034](https://github.com/sergiught/openfga-cli/commit/96e1034d277a67ef479f2c3d3f4bef40d9238068))
* **playground:** API log label honors OPENFGA_PROFILE/FGA_PROFILE (CFG-26) ([73073d0](https://github.com/sergiught/openfga-cli/commit/73073d0f887a46ac22503b15ae77485eb53fa077))
* **playground:** blank line between the assertion form's last field and its hint ([2a3f7f2](https://github.com/sergiught/openfga-cli/commit/2a3f7f21c586ad488a99d3a01d69148c46b0e26f))
* **playground:** cap query dashboard and sidebar height so the status bar survives short terminals ([1e9f009](https://github.com/sergiught/openfga-cli/commit/1e9f0092c49dbb5406e809fdb2492714740f2adc))
* **playground:** consistent tab keycap hint across section states ([7e91118](https://github.com/sergiught/openfga-cli/commit/7e91118b462f28496a9c3f851b40ab468c1bb197))
* **playground:** consistent, persistent query errors; capitalize context labels ([0f76a04](https://github.com/sergiught/openfga-cli/commit/0f76a04276fc8d2dd9730b4b5d186698327e7585))
* **playground:** don't strand the Model view on a stale pinned model_id (TUI-33) ([b1e9de1](https://github.com/sergiught/openfga-cli/commit/b1e9de136256f2d4429e467b33516afe3317be24))
* **playground:** follow the just-added row after a write (TUI-34) ([d89cec3](https://github.com/sergiught/openfga-cli/commit/d89cec3e13d2e0fcaeb85b833d5ffbc74b74a5a2))
* **playground:** gate verdict flash on badge results; skip empty preview header ([f0bc61c](https://github.com/sergiught/openfga-cli/commit/f0bc61c36881e0228c992111d4cc7a166dcea83d))
* **playground:** honest assertion toast, working palette filter and hint fixes ([289165e](https://github.com/sergiught/openfga-cli/commit/289165eef8eaa429c83a3abc1fe2a6e40d8c3963))
* **playground:** inline query context/contextual tuples (drop unreachable `c` key) ([ef07db6](https://github.com/sergiught/openfga-cli/commit/ef07db6fb1fff3266fb85393bd6c260833b73150))
* **playground:** keep assertion filter clean in compact mode ([f6583ec](https://github.com/sergiught/openfga-cli/commit/f6583ecdb2b8bc9833a18f653cc2b904bc033144))
* **playground:** keep cursor in view after resize; document cursor-past-width ([ce1ef8f](https://github.com/sergiught/openfga-cli/commit/ce1ef8f04ad8dea324922b9559dada0389476013))
* **playground:** keep the query editable after running it ([9532bf5](https://github.com/sergiught/openfga-cli/commit/9532bf54bbbcd7b1acad755e026b284ff64a3546))
* **playground:** let the boot-time size report start the entrance instead of killing it ([fbeb572](https://github.com/sergiught/openfga-cli/commit/fbeb5725c1151ca7135485bb59b9c83755e94b77))
* **playground:** preserve graph viewport scroll offsets across terminal resizes ([01e76bd](https://github.com/sergiught/openfga-cli/commit/01e76bde7b5776c8389b60c48ca3656880e89b66))
* **playground:** record query history mode from the completed query, not live UI state ([1aaecba](https://github.com/sergiught/openfga-cli/commit/1aaecbad51a971bc5769d556e23c294b67993ced))
* **playground:** scope API log origin label to the active profile ([fc59c6d](https://github.com/sergiught/openfga-cli/commit/fc59c6d1cb6efd34e2325147e60fe6060817246f))
* **playground:** show apply error once (footer, not also a toast) while editing ([72c52db](https://github.com/sergiught/openfga-cli/commit/72c52db5a0f5f43250b70ee76a94af764425691e))
* **playground:** size dialog content to the dialog so modal corners stay on screen ([f98aca9](https://github.com/sergiught/openfga-cli/commit/f98aca915a584c7d855c2dc4ffbfe2c5ed8bee48))
* **playground:** size query form to fit inside its box (no more clipped … column) ([32bda78](https://github.com/sergiught/openfga-cli/commit/32bda7853080d501d331936f4f9fed9f63d33655))
* **playground:** size section lists to the master-detail split width ([01f81ba](https://github.com/sergiught/openfga-cli/commit/01f81ba914a3f4015b991b998442c68f7a437523))
* **playground:** splash auto-dismisses when the shimmer completes ([997ff25](https://github.com/sergiught/openfga-cli/commit/997ff2550b5016a6365995d7886ae944a66bdbe2))
* **playground:** TUI correctness, secret handling and rerun ergonomics ([44b1a55](https://github.com/sergiught/openfga-cli/commit/44b1a5514f02510b28405759f025eb2268b55cc7))
* **playground:** wrap long editor error footer instead of truncating ([a4961a2](https://github.com/sergiught/openfga-cli/commit/a4961a2f3252fbc1c4fa4e07645514304485d1a1))
* **profiles:** show a masked private_key row for private_key_jwt (AUTH-9) ([575bc7d](https://github.com/sergiught/openfga-cli/commit/575bc7db7b35db3bde44c7cb9fbfce0c82e51553))
* **profiles:** usage exit codes + confirm the wide auth unset (CLI-28, CLI-29) ([10553e9](https://github.com/sergiught/openfga-cli/commit/10553e95088984d2b1e112e05f45b1d802f15503))
* **query:** flag parity for expand + swap-catching validation (CLI-23, CLI-24) ([ac9bea0](https://github.com/sergiught/openfga-cli/commit/ac9bea0653c4d56fe15d1936d145f1ab65c17bad))
* **shell:** align sidebar context (connection status) icon with the nav tab icons ([39f30bd](https://github.com/sergiught/openfga-cli/commit/39f30bd133151fdd1a30f382775f4a00f8d90955))
* **shell:** correct sidebar/main width math so regions fill the full width ([462c3ae](https://github.com/sergiught/openfga-cli/commit/462c3aeccf8314a3aea94bf304193a81361d8eb2))
* **shell:** drop painted panel backgrounds to eliminate bg-discontinuity artifacts; structure via borders ([a1b6f70](https://github.com/sergiught/openfga-cli/commit/a1b6f701c472efa7877144aa348f20e0c1434602))
* **shell:** drop sidebar tagline, show version only (no mid-word truncation) ([89d0540](https://github.com/sergiught/openfga-cli/commit/89d0540f59bfed9a2ddb9790b3d12cafad571a10))
* **shell:** make the modal panel fill cleanly to its border ([b252869](https://github.com/sergiught/openfga-cli/commit/b252869039bc0421742701bae4d06b4af0c72d96))
* **shell:** show badge on active nav item; test splash keypress dismissal ([ad4bcd3](https://github.com/sergiught/openfga-cli/commit/ad4bcd3d00afd1ddac4f18de63ba5407fbe6d698))
* **shell:** theme the modal dialog and form inputs ([1d6c980](https://github.com/sergiught/openfga-cli/commit/1d6c98095b4a69582d88aa4bce124bd8db0b7340))
* **shell:** truncate content and clamp frame to terminal size to prevent wrap-induced overflow ([8d826c8](https://github.com/sergiught/openfga-cli/commit/8d826c8e140ffcd11d2494e1a1c426e2bcaf4b7e))
* **style:** SectionHeader pads to exact width when the title fills it ([6b76e7f](https://github.com/sergiught/openfga-cli/commit/6b76e7fc9d6fec2b9e5023b34d2585596c3eb194))
* **test:** forward D-Bus session to the keyring e2e subprocess ([027aeaf](https://github.com/sergiught/openfga-cli/commit/027aeafe9b8e494e4cff7c1439e0f8ad4942b0ca))
* **toast:** cap toast text width so wide errors never overlap the sidebar ([82de1f0](https://github.com/sergiught/openfga-cli/commit/82de1f0469271d3d5c9fa8faa16e11a5591b8591))
* **tui:** error toasts auto-expire instead of sticking forever ([b97797d](https://github.com/sergiught/openfga-cli/commit/b97797d35e11f9219f7264a9f2b4fe25f6396a03))
* **tui:** fill toast background behind the icon separator and wrapped lines ([1c38a23](https://github.com/sergiught/openfga-cli/commit/1c38a2384f2804efa42865170a9caa7e4c39efb3))
* **tui:** harden playground state and interactions ([3a9d6ca](https://github.com/sergiught/openfga-cli/commit/3a9d6ca1f4f05aaee1726d01505981df23795257))
* **tui:** prevent stale state and unsafe rendering ([e4c77b1](https://github.com/sergiught/openfga-cli/commit/e4c77b1de9ebee82718b8be0e3688928808383da))
* **tui:** symmetric graph pan and accurate form key hints ([3f17030](https://github.com/sergiught/openfga-cli/commit/3f17030da314fb4142c30fbf7ebcbbe985d98433))


### Performance

* **tui:** stop the spinner tick loop when idle ([1dc38c5](https://github.com/sergiught/openfga-cli/commit/1dc38c56ae0cf80721a0be9922e65de1728a09a5))


### Refactors

* **config:** remove legacy api_token field ([7b076d1](https://github.com/sergiught/openfga-cli/commit/7b076d100c26c7d6157e787477dd1cbbf22f3955))
* **fga:** share context parsers, fix positional/flag Triple ([c844168](https://github.com/sergiught/openfga-cli/commit/c84416828e21bbcdf75580b717a0b58b46928439))
* **playground:** editorBody uses editorViewportRows ([5c4b56e](https://github.com/sergiught/openfga-cli/commit/5c4b56eba93333b4193fc669ade2fc60d1493c97))
* **playground:** guard diagnostics reparse; test multi-error ordering ([f126f4b](https://github.com/sergiught/openfga-cli/commit/f126f4ba0f7696a06a8ad7eaed1eb4ea8a5eea25))
* rename app package and App type to cli/CLI ([f983089](https://github.com/sergiught/openfga-cli/commit/f983089fbfa78c0ec835d2ca2e898734eed3d3cb))


### Tests

* add seeded OpenFGA + auth0-mock demo stack for OAuth flows ([3dafb13](https://github.com/sergiught/openfga-cli/commit/3dafb1358f7f12516989888de9dcfda678a22d40))
* **cli:** black-box e2e coverage for command behavior ([d33f7e6](https://github.com/sergiught/openfga-cli/commit/d33f7e6b10923321d901d05627999392c8e22b0a))
* **oauth:** seed the GitHub authorization model + varied tuples ([8e8833c](https://github.com/sergiught/openfga-cli/commit/8e8833c8fd08377e79af50079d38b27725fe6041))
* **playground:** assert compact toggle drops the detail card ([7f4bb09](https://github.com/sergiught/openfga-cli/commit/7f4bb094c9d7d9fe1030374ba3e4d9fae21beac7))
* **playground:** make verdict-flash regression test discriminate the badge gate ([3897f16](https://github.com/sergiught/openfga-cli/commit/3897f16db715e8938be68d5706edbefaae5ed86d))


### Documentation

* add README, MIT LICENSE, and CONTRIBUTING ([7c5ce21](https://github.com/sergiught/openfga-cli/commit/7c5ce21643834fc90b528113f2b2a7db9b85fa77))
* add repo banner ([47b1723](https://github.com/sergiught/openfga-cli/commit/47b1723ea25a94d573b4aebbdc612f8f0694bffd))
* clarify --store/--model vs --store-id/--model-id flag naming ([567805e](https://github.com/sergiught/openfga-cli/commit/567805e4af4cd01e93dd68bb932da390f371bd04))
* correct env vars, examples and contributing guide ([eb3dd5b](https://github.com/sergiught/openfga-cli/commit/eb3dd5bbeabd089efbd2998b7d39ee5a5cb742ce))
* document hardened CLI and release workflows ([e5e40ea](https://github.com/sergiught/openfga-cli/commit/e5e40ea6b9e249503d14596f9ed71b227325e4b7))
* document OAuth env vars and correct stale help/README copy ([50addd5](https://github.com/sergiught/openfga-cli/commit/50addd56f5df96d2d0305f1476fd102ad34e1eeb))
* document that model write accepts .fga DSL (DOC-12) ([283f0af](https://github.com/sergiught/openfga-cli/commit/283f0afa56b4b3d9d0b97fc3d506549def7c140b))
* embed playground and quickstart demo GIFs in README ([8baef23](https://github.com/sergiught/openfga-cli/commit/8baef239858228c4e944a3a596f1dd3e0df821a7))
* **examples:** add generated CLI and playground demo GIFs ([cd4adc5](https://github.com/sergiught/openfga-cli/commit/cd4adc59c4a0ca118fa29cc97b0ba0f9e2f644ae))
* **examples:** add VHS tapes and make gifs target for CLI/TUI demos ([6fe1887](https://github.com/sergiught/openfga-cli/commit/6fe18870e212ee4989bb86e86bf7a95a05da9ef3))
* **examples:** end hero demo with an allowed check and its resolution ([b812faf](https://github.com/sergiught/openfga-cli/commit/b812faf03452a39b562325c68243a86a7df12c2b))
* **examples:** render tab icons and enlarge demo GIFs ([ca4095b](https://github.com/sergiught/openfga-cli/commit/ca4095b7174ff7b3afff1efd51394a85e2aad55c))
* **examples:** richer playground demo and smaller quickstart GIF ([98b73ee](https://github.com/sergiught/openfga-cli/commit/98b73ee1f25516973020b885a4b8df34f112140d))
* **examples:** use .fga model and move tapes to examples/tapes ([ade2b42](https://github.com/sergiught/openfga-cli/commit/ade2b42a4caca71e337254c9d5b3131f6e93f939))
* **examples:** use ctrl+r for the resolution in the hero demo ([21ffc42](https://github.com/sergiught/openfga-cli/commit/21ffc42a2a2658fcce03247b6f22dd9548bc78ab))
* improve onboarding and operational guidance ([c5b6a68](https://github.com/sergiught/openfga-cli/commit/c5b6a68a5371476f64c964a6eaa2445dd0d9dd9f))
* **readme:** show model.fga DSL in quickstart and reorder the playground hero gif ([2d34198](https://github.com/sergiught/openfga-cli/commit/2d3419872641b4fb6b1b758f92eff393d50afc2c))
* **shell:** fix package doc — structure comes from headers, not borders ([6ea6ed0](https://github.com/sergiught/openfga-cli/commit/6ea6ed07c31ff191e7a7047e6a57ecf7bfd40a71))
* **shell:** refresh stale wordmark comment; reconcile spec shimmer-axis wording ([734f202](https://github.com/sergiught/openfga-cli/commit/734f202f933a67891cd9b4de2a4f67fa7c582a97))


### Build

* add Makefile and GitHub issue/PR templates ([d2631d8](https://github.com/sergiught/openfga-cli/commit/d2631d88d9f05e20f7165e17834cf537d2f952c1))
* add release pipeline, CI, and distribution ([4110409](https://github.com/sergiught/openfga-cli/commit/41104092b5a7b4ea7b53884cbcff6f020210f596))
* publish container image as ghcr.io/sergiught/ofga ([6dfd144](https://github.com/sergiught/openfga-cli/commit/6dfd14494af950dcc4bdd16b3e7811281ad62f89))
* require go 1.26.5 and derive Go version from go.mod in CI ([b26c33e](https://github.com/sergiught/openfga-cli/commit/b26c33ed23013c21aff616372e9bb1d63526e342))
* scaffold Homebrew tap and AUR packaging ([a79d387](https://github.com/sergiught/openfga-cli/commit/a79d387114c47e1a0dfc940732ddb078be5fb913))


### Chores

* release 0.263.0 ([f30b7de](https://github.com/sergiught/openfga-cli/commit/f30b7debf387d7763e936f8adcfced4a702d2427))
