## What changed after upstream review

| Case | Evidence | Outcome |
| --- | --- | --- |
| Lago timestamp precision (L3) | [Report #888](https://github.com/getlago/lago/issues/888) · [PR #889](https://github.com/getlago/lago/pull/889) | **Merged** on December 1, 2026 with a regression test. |
| Lago Kafka ordering (L1) | [Maintainer response on #890](https://github.com/getlago/lago/issues/890#issuecomment-7305933136) | **Closed with clarification.** The maintainer confirmed the ordering and explained that downstream consumers deduplicate messages. We retract our double-billing claim. The investigation also exposed a separate risk of committing past a failed record. |
| Lago retry handling | [PR #893](https://github.com/getlago/lago/pull/893) · [PR #894](https://github.com/getlago/lago/pull/894) | **Merged by Lago.** Their solution preserves the required ordering and retries pending work. These changes differ from the original local candidate. |
| Lago prefix commit | [Report #910](https://github.com/getlago/lago/issues/910) · [PR #912](https://github.com/getlago/lago/pull/912) | **Proposed** as of December 23, 2026. This follow-up is separate from the 21 cases below. |
