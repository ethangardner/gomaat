# 19. Breaking changes ship in major releases; a deprecation warning is optional

- **Status:** Accepted
- **Date:** 2026-12-28

## Context

[ADR 0013](0013-semver-and-changelog.md) deferred a deprecation policy for flags and output columns (#26) and asked for a decision before the first breaking change after 1.0. v2.0.0 is that release (#169).

Options considered:

- **Major release and upgrade notes, with a deprecation warning encouraged but not required.**
- **Require a warning for at least one minor release first**, as #26 suggested. Rejected: v2.0.0's own breaking changes had no warning period, so it wouldn't meet the rule. Many of them, such as different defaults, counts and JSON types, also have no old flag to warn about.
- **Keep deferring.** Rejected: people scripting against gomaat couldn't tell what to expect.

## Decision

Breaking changes to flags, arguments, defaults, output columns, or the type or meaning of output values ship only in major releases. The changelog labels each one **Breaking** and has an "Upgrading from" section saying what to change. Warning about a removal in an earlier minor release is encouraged when it's practical, but not required.

## Consequences

- Staying on one major version is enough to keep scripts working, apart from bug fixes.
- Someone who upgrades without reading the changelog can hit a breaking change with no earlier warning.
- Revisit this if users report being caught out by a major release.

## Sources

- Issues #26, #169
