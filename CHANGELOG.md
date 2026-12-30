# Changelog

## [1.6.0](https://github.com/jfroy/kabbie/compare/v1.5.0...v1.6.0) (2026-12-30)


### Features

* coordinate extended SMART tests and scrubs using live ZFS topology ([#39](https://github.com/jfroy/kabbie/issues/39)) ([ca6d9a1](https://github.com/jfroy/kabbie/commit/ca6d9a12f41dbb8bbea234d59d77f63f3dc471ca))
* spread per-drive extended SMART tests across the quarter ([#37](https://github.com/jfroy/kabbie/issues/37)) ([fdd1e81](https://github.com/jfroy/kabbie/commit/fdd1e819f13f33d05300f4d65f3aa0e6970edaf5))

## [1.5.0](https://github.com/jfroy/kabbie/compare/v1.4.0...v1.5.0) (2026-12-30)


### Features

* detect school closures and report upcoming maintenance ([#35](https://github.com/jfroy/kabbie/issues/35)) ([aa361b5](https://github.com/jfroy/kabbie/commit/aa361b51db7e83914ffb3049df5d24c7976c10e5))

## [1.4.0](https://github.com/jfroy/kabbie/compare/v1.3.0...v1.4.0) (2026-12-30)


### Features

* schedule ZFS scrubs around holidays and school breaks ([#33](https://github.com/jfroy/kabbie/issues/33)) ([4857d40](https://github.com/jfroy/kabbie/commit/4857d4059a17e2523d442de399a165100294a406))

## [1.3.0](https://github.com/jfroy/kabbie/compare/v1.2.0...v1.3.0) (2026-12-28)


### Features

* stagger quarterly SMART tests and report active tests ([#32](https://github.com/jfroy/kabbie/issues/32)) ([a899aac](https://github.com/jfroy/kabbie/commit/a899aac1a94f76a6ec06460acc0ca98ab82266d0))


### Bug Fixes

* **deps:** pin alpine docker tag to deacde4 ([3492bd7](https://github.com/jfroy/kabbie/commit/3492bd773ec609f4479261eec82303945a2c2680))
* **deps:** update go toolchain ([eae8e19](https://github.com/jfroy/kabbie/commit/eae8e19ad59397c605295d2a8e15826f0203c6fc))

## [1.2.0](https://github.com/jfroy/kabbie/compare/v1.1.0...v1.2.0) (2026-12-24)


### Features

* **smarttest:** discover NVMe self-tests and report per-drive support ([#29](https://github.com/jfroy/kabbie/issues/29)) ([8d272c3](https://github.com/jfroy/kabbie/commit/8d272c3cbdeb80b1e169cf8a2369ee32e3e64509))

## [1.1.0](https://github.com/jfroy/kabbie/compare/v1.0.0...v1.1.0) (2026-12-24)


### Features

* **smarttest:** schedule node-local ZFS scrubs and ATA maintenance independently ([#27](https://github.com/jfroy/kabbie/issues/27)) ([897017f](https://github.com/jfroy/kabbie/commit/897017fc16dd9fa15ec312c524c7b1bd5d282459))

## 1.0.0 (2026-12-24)


### Features

* **gha:** add workflow for tnu ([ce6bbd3](https://github.com/jfroy/kabbie/commit/ce6bbd340615a6165a5d9672346b469d4e7b4f4f))
* **smarttest:** add a read-only SMART history collector ([#22](https://github.com/jfroy/kabbie/issues/22)) ([45e29cc](https://github.com/jfroy/kabbie/commit/45e29ccbadb39217239d45eefa475a65c9c04c9a))
* **tnu:** add reboot-mode flag ([7b4074f](https://github.com/jfroy/kabbie/commit/7b4074fecc82cb52daf606e3c1d22a4ab3413bd9))
* **tnu:** handle schematic upgrades ([d5e7157](https://github.com/jfroy/kabbie/commit/d5e71572862ca787ba18e9661402966c1578b3cc))
* **tnu:** print the node name ([96efe99](https://github.com/jfroy/kabbie/commit/96efe99eda1183893969c7dee09955dec2d41aca))
* **tnu:** talos node upgrade ([1b18ae6](https://github.com/jfroy/kabbie/commit/1b18ae62d706634f32d8da071b878ae058be42c6))


### Bug Fixes

* allow conveyance test type ([9a08298](https://github.com/jfroy/kabbie/commit/9a082981b86d6ffb49c7dfa0bb88e7d438867ab4))
* **deps:** update module github.com/cosi-project/runtime to v0.8.1 ([654ef2f](https://github.com/jfroy/kabbie/commit/654ef2f2132a44c733d58831b37c002acd86c525))
* **deps:** update module github.com/cosi-project/runtime to v0.9.0 ([189b8b2](https://github.com/jfroy/kabbie/commit/189b8b266a86ca9c46823ab636d4f79aed28627b))
* **deps:** update module github.com/cosi-project/runtime to v0.9.2 ([b2043fb](https://github.com/jfroy/kabbie/commit/b2043fb4058986dd8ff39085ec08e43e91c91646))
* **deps:** update module github.com/siderolabs/talos/pkg/machinery to v1.9.1 ([bbd6218](https://github.com/jfroy/kabbie/commit/bbd6218b658d21c9ce0149f4eeaae4e60ce04b8f))
* **deps:** update module github.com/siderolabs/talos/pkg/machinery to v1.9.3 ([4b6b7fb](https://github.com/jfroy/kabbie/commit/4b6b7fb0a4602a2d0db9567967a6653df0d58f8b))
* **gha:** fix workflows for PR ([f3836bf](https://github.com/jfroy/kabbie/commit/f3836bfba152ce8a01120a4b0847918c645c5ddf))
* **tnu:** cross compile ([9ab068e](https://github.com/jfroy/kabbie/commit/9ab068e2e9df2b175287a59c3f0fa4143dcbdabf))
* **tnu:** set node on context ([bed8eac](https://github.com/jfroy/kabbie/commit/bed8eacc93b960234e76c166bfe30dc51fbef89d))
* **tnu:** update go deps ([9d8424b](https://github.com/jfroy/kabbie/commit/9d8424b5b59d64e09e4a60743cee717334caea19))
* **tnu:** wait forever after issuing upgrade ([aa7f734](https://github.com/jfroy/kabbie/commit/aa7f734ae81ab04964d71f546d671354ba578555))
