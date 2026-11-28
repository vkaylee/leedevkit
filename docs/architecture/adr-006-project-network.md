# ADR-006: Project development network

- Status: proposed
- Date: 2026-11-28
- Owner: LeeDevKit maintainers

## Context

Playwright and debug tools need internal access to development services without hardcoding Compose-generated network names. Separate test runs must not resolve development databases or other runs' identically named services.

## Decision

Derive a persistent project development network from the configured namespace or project path, with an optional explicit name. As an exception to ADR-003's Compose-owned network lifecycle, LeeDevKit creates and checks this external network's ownership label before use so independently launched tools can join it. Compose continues to own its ordinary project networks and containers. Attach compatible dev services through a temporary Compose override; preserve existing service networks and respect all explicit `network_mode` settings. Playwright and the explicitly selected development Debug MCP can attach to the same network. Debug MCP verifies ownership and live Compose project membership before attachment. Test stacks retain per-run Compose networks.

## Alternatives

- Require each project to manually configure a shared network: less automation, retained for explicitly configured tool networks.
- Attach test stacks to the development network: rejected because shared service DNS aliases can resolve to the wrong database.
- Replace the existing Compose networks: rejected because it breaks existing connectivity and isolation.

## Security and operations

Adding dev services to a shared network broadens connectivity between previously segmented services. This is a development-only boundary, not an authorization control; authentication and least-privilege database accounts remain necessary. Network label mismatches fail closed, including namespace collisions across project roots. Service modes such as `none` and `host` are not modified. Debug MCP retains environment, service and network checks; a network does not add a database adapter. Test stack isolation depends on its Compose configuration not explicitly joining the development network.

The network persists through dev teardown and is not removed by test cleanup. Without a namespace, moving the project changes its derived identity. Existing networks without the expected owner label are not adopted automatically. Container-provider support requires the corresponding verified network capabilities.

## Migration and rollback

No changes to project Compose files are required. An existing dev stack may need recreation to acquire the additional network. Roll back by using the previous LeeDevKit release; existing project data and networks are not removed. Remove a no-longer-needed network only after explicit inspection and user authorization.
