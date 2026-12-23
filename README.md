<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/kavach-banner-dark.png">
    <img alt="kavach" src="assets/kavach-banner-light.png" width="380">
  </picture>
</p>

[![ci](https://github.com/kavachlabs/kavach/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/kavachlabs/kavach/actions/workflows/ci.yml)
[![sdk](https://github.com/kavachlabs/kavach/actions/workflows/sdk.yml/badge.svg?branch=main)](https://github.com/kavachlabs/kavach/actions/workflows/sdk.yml)
[![release](https://github.com/kavachlabs/kavach/actions/workflows/release.yml/badge.svg)](https://github.com/kavachlabs/kavach/releases)
[![codecov](https://codecov.io/gh/kavachlabs/kavach/graph/badge.svg?branch=main)](https://codecov.io/gh/kavachlabs/kavach)

# Kavach

**Your patch fixed the crash. What happens on the next transfer?**

Kavach replays a recorded backend failure against two builds. It changes inputs, timing and delivery order, keeps the cases that break the old build in the same way, and checks the patch against those cases and nearby successful requests.

[**Try the browser simulator**](https://www.thekavachlabs.com/sim) · [Run the ledger locally](#run-the-ledger-locally) · [Connect a service](docs/getting-started.md) · [CLI reference](CLI.md)

[![Watch the ledger crash, then compare a deposit-only patch with a general fix](assets/kavach-demo-dark.gif)](assets/kavach-hero-dark.mp4)

## Two patches pass the original incident

A wallet receives a deposit with `"amount": null`. Both patches reject that deposit. Change just `"type"` to `"transfer"` and the first patch still crashes.

| Build | Recorded deposit | Variants that reproduce the crash | Verdict |
| --- | --- | --- | --- |
| Original | Crashes | 54 of 64 candidates reproduce it | `still_failing@32` |
| Guard deposits only | Rejects it | 47 of 54 pass | `variant_failed(7)@23` |
| Guard all missing amounts | Rejects it | 54 of 54 pass | `fixed` |

Both patches also matched the old build on **47 regression checks**. These are results for the [bundled example](examples/ledger), with two deliberately different fixes. Counts can change as the generator evolves.

## Run the ledger locally

With Go 1.23.8 or later, run this from the repository root. No database, broker, API key or running service is needed.

```sh
git clone https://github.com/kavachlabs/kavach.git
cd kavach
go test -count=1 -v -run '^TestVerifyCandidateFixes$' ./examples/ledger/sdk
```

Look for `fixed` on `nil_check` and `variant_failed` on `deposits_only` and `skip_evt-008`. The Go test passes when Kavach catches both narrow patches. [Run the CLI walkthrough](docs/getting-started.md#compare-three-ledger-builds) to inspect the input and save a failing variant.

## Use it on a service

Install the CLI and recorder with `brew install kavachlabs/tap/kavach` or download a [release](https://github.com/kavachlabs/kavach/releases). Pick the workflow that matches what you have.

| I have… | Start here |
| --- | --- |
| A Go or Node backend | [Wrap the clients and record a request](docs/getting-started.md#record-your-own-service) |
| A recorded failure and a candidate fix | `kavach diff incident.kavach --old ./before --new ./after` |
| Healthy traffic and a business rule | [Explore retries, duplicates and faults](CLI.md) |
| A coding agent | [Install the local MCP server or skills](docs/getting-started.md#with-an-ai-agent) |
| A pull request | [Run the GitHub Action](docs/getting-started.md#in-ci-github-actions) |

The service needs a replay host. The [SDKs](docs/getting-started.md#sdks) provide integrations, and [the wire protocol](INTEGRATING.md) works across languages. Record the inputs and effects that matter to your rule. Review captured data before sharing fixtures.

## How much does a passing result tell me?

`fixed` covers the recorded behavior, stated invariants and tested variants. If the recording only contains restocks, the generator can miss a bug that appears on returns. In our [short-history experiment](BENCHMARKS.md), five narrow fixes survived 19 incident checks. [Run the counterexample](bench/unseen_test.go).

On Lago, a [maintainer explained](https://github.com/getlago/lago/issues/890#issuecomment-7305933136) how downstream deduplication changed the impact of a duplicate Kafka message. Investigating the report exposed a separate retry problem. [See the evidence and upstream status](TROPHIES.md).

## Get involved

[Report an issue](https://github.com/kavachlabs/kavach/issues) · [Contribute](CONTRIBUTING.md) · [Understand the protocol](SPEC.md) · [Visualize a recording](MAP.md) · [Read the benchmarks](BENCHMARKS.md)

## Open source

Kavach is licensed under [Apache 2.0](LICENSE). The core replayer, flight recorder, CLI, Go & TypeScript SDKs, and MCP server are Apache 2.0 and will stay that way. Contributions are accepted under the [Developer Certificate of Origin](DCO).
