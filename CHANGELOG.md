# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## 0.0.39 - 2026-12-14



### 🐛 Bug Fixes

- Bump path-scoped releases from the latest stable tag



## 0.0.38 - 2026-12-14



### 🎉 Features

- Prepare release files on the checked-out commit for CI



### 📦 Build System

- Prepare release v0.0.38 (#33)



## 0.0.37 - 2026-12-11



### 🐛 Bug Fixes

- Preserve imported changelog sections for release contexts



### 📦 Build System

- Prepare release v0.0.37 (#32)



## 0.0.36 - 2026-12-11



### 🎉 Features

- Support independent release contexts in monorepos



### 📦 Build System

- Prepare release v0.0.36 (#31)



## 0.0.35 - 2026-10-27



### 🐛 Bug Fixes

- Close superseded release pull requests



### 📚 Documentation

- Document 0.x bump overrides in the releasepr skill (#28)



### 📦 Build System

- Prepare release v0.0.35 (#29)
- Release v0.0.35
- Release v0.0.35



## 0.0.34 - 2026-10-24



### 🐛 Bug Fixes

- Preserve pending release notes across predecessor tags (#26)



### 📦 Build System

- Release v0.0.34



## 0.0.33 - 2026-10-24



### 🐛 Bug Fixes

- Scope release PR notes to the planned predecessor (#24)



### 📦 Build System

- Release v0.0.33



## 0.0.32 - 2026-10-23



### 🐛 Bug Fixes

- Recognize bridge tags when selecting release predecessors (#22)



### 📦 Build System

- Release v0.0.32



## 0.0.31 - 2026-10-23



### 🐛 Bug Fixes

- Keep Release-As declarations through prereleases until the next stable



### 📦 Build System

- Prepare release v0.0.31
- Release v0.0.31



## 0.0.30 - 2026-10-23



### 🎉 Features

- Scope stable releases after betas and honor Release-As footers



### 📦 Build System

- Prepare release v0.0.30
- Release v0.0.30



### 🔧 CI/CD

- Drop the unused npm authentication gate



## 0.0.29 - 2026-08-20



### 🐛 Bug Fixes

- Bound release pull request bodies



### 📦 Build System

- Prepare release v0.0.29
- Release v0.0.29



## 0.0.28 - 2026-08-13



### 🐛 Bug Fixes

- Use conventional release pr titles



### 📦 Build System

- Release v0.0.28



## 0.0.27 - 2026-08-13



### Other Changes

- Release v0.0.27



### 🐛 Bug Fixes

- Generate semantic release pr titles



## 0.0.26 - 2026-08-13



### Other Changes

- Prepare release v0.0.26 (#16)



### 🐛 Bug Fixes

- Allow verified release tag recovery



## 0.0.25 - 2026-07-29



### Other Changes

- Prepare release v0.0.25 (#15)



### 🐛 Bug Fixes

- Scope explicit release bodies to planned ranges (#14)



## 0.0.24 - 2026-07-26



### Other Changes

- Prepare release v0.0.24 (#13)



### 🎉 Features

- Add explicit release plans



### 🧪 Testing

- Isolate dry-run CI environment



## 0.0.23 - 2026-07-17



### Other Changes

- Prepare release v0.0.23 (#12)



### 🐛 Bug Fixes

- Reopen pull request
- Accept opaque GitHub tokens



### 📚 Documentation

- Official skill
- Design release PR preservation
- Design opaque GitHub token validation



## 0.0.22 - 2026-05-18



### Other Changes

- Prepare release v0.0.22 (#11)



### 🎉 Features

- Custom hooks



### 🐛 Bug Fixes

- Lint errors



## 0.0.21 - 2026-05-02



### Other Changes

- Release v0.0.21



### 🐛 Bug Fixes

- Skip release checks when no release branch



## 0.0.20 - 2026-05-02



### 🐛 Bug Fixes

- Restore automatic release workflows
- Align bun lockfile with manifest
- Update existing release branch
- Dispatch release pr checks
- Split release notes history and body



## 0.0.19 - 2026-05-01



### 🐛 Bug Fixes

- Publish release notes body contract



## 0.0.18 - 2026-05-01



### 🐛 Bug Fixes

- Scope release notes changelog



## 0.0.17 - 2026-04-14



### Other Changes

- Prepare release v0.0.17 (#8)



### 🎉 Features

- *(repo)* Add release notes



## 0.0.16 - 2026-04-14



### Other Changes

- Prepare release v0.0.16 (#7)



### 🐛 Bug Fixes

- *(repo)* Many fixes



## 0.0.15 - 2025-10-11



### 🐛 Bug Fixes

- *(repo)* Changelog generation



### 🔧 CI/CD

- *(release)* Prepare release v0.0.15 (#6)



## 0.0.14 - 2025-10-11



### ♻️  Refactoring

- *(repo)* Improve performance



### 🔧 CI/CD

- *(release)* Prepare release v0.0.14 (#5)



## 0.0.13 - 2025-10-11



### ♻️  Refactoring

- *(repo)* General improvements



### 🔧 CI/CD

- *(release)* Prepare release v0.0.13 (#4)



## 0.0.12 - 2025-10-11



### ♻️  Refactoring

- *(repo)* Improve log format



### 🐛 Bug Fixes

- *(repo)* Package json generating
- *(repo)* Root command



### 🔧 CI/CD

- *(release)* Prepare release v0.0.12 (#3)



## 0.0.11 - 2025-10-11



### 🐛 Bug Fixes

- *(repo)* Improve logging and env vars



### 🔧 CI/CD

- *(release)* Prepare release v0.0.11 (#2)
- *(repo)* Remove NPM publish from release action



## 0.0.10 - 2025-09-27



### 🎉 Features

- *(repo)* Initial commit
- *(repo)* Make flexible



### 🐛 Bug Fixes

- *(repo)* Add bun



### 📦 Build System

- *(repo)* Fix lint errors
- *(repo)* Fix CI errors
- *(repo)* Add goreleaser config
- *(repo)* Bun install fix



### 🔧 CI/CD

- *(release)* Prepare release v0.0.10 (#1)
- *(repo)* Fix bun action
- *(repo)* Fix build


[0.0.39]: https://github.com/compozy/releasepr/compare/v0.0.38...v0.0.39
[0.0.38]: https://github.com/compozy/releasepr/compare/v0.0.37...v0.0.38
[0.0.37]: https://github.com/compozy/releasepr/compare/v0.0.36...v0.0.37
[0.0.36]: https://github.com/compozy/releasepr/compare/v0.0.35...v0.0.36
[0.0.35]: https://github.com/compozy/releasepr/compare/v0.0.34...v0.0.35
[0.0.34]: https://github.com/compozy/releasepr/compare/v0.0.33...v0.0.34
[0.0.33]: https://github.com/compozy/releasepr/compare/v0.0.32...v0.0.33
[0.0.32]: https://github.com/compozy/releasepr/compare/v0.0.31...v0.0.32
[0.0.31]: https://github.com/compozy/releasepr/compare/v0.0.30...v0.0.31
[0.0.30]: https://github.com/compozy/releasepr/compare/v0.0.29...v0.0.30
[0.0.29]: https://github.com/compozy/releasepr/compare/v0.0.28...v0.0.29
[0.0.28]: https://github.com/compozy/releasepr/compare/v0.0.27...v0.0.28
[0.0.27]: https://github.com/compozy/releasepr/compare/v0.0.26...v0.0.27
[0.0.26]: https://github.com/compozy/releasepr/compare/v0.0.25...v0.0.26
[0.0.25]: https://github.com/compozy/releasepr/compare/v0.0.24...v0.0.25
[0.0.24]: https://github.com/compozy/releasepr/compare/v0.0.23...v0.0.24
[0.0.23]: https://github.com/compozy/releasepr/compare/v0.0.22...v0.0.23
[0.0.22]: https://github.com/compozy/releasepr/compare/v0.0.21...v0.0.22
[0.0.21]: https://github.com/compozy/releasepr/compare/v0.0.20...v0.0.21
[0.0.20]: https://github.com/compozy/releasepr/compare/v0.0.19...v0.0.20
[0.0.19]: https://github.com/compozy/releasepr/compare/v0.0.18...v0.0.19
[0.0.18]: https://github.com/compozy/releasepr/compare/v0.0.17...v0.0.18
[0.0.17]: https://github.com/compozy/releasepr/compare/v0.0.16...v0.0.17
[0.0.16]: https://github.com/compozy/releasepr/compare/v0.0.15...v0.0.16
[0.0.15]: https://github.com/compozy/releasepr/compare/v0.0.14...v0.0.15
[0.0.14]: https://github.com/compozy/releasepr/compare/v0.0.13...v0.0.14
[0.0.13]: https://github.com/compozy/releasepr/compare/v0.0.12...v0.0.13
[0.0.12]: https://github.com/compozy/releasepr/compare/v0.0.11...v0.0.12
[0.0.11]: https://github.com/compozy/releasepr/compare/v0.0.10...v0.0.11
[0.0.10]: https://github.com/compozy/releasepr/releases/tag/v0.0.10
---
*Generated by [git-cliff](https://git-cliff.org)*