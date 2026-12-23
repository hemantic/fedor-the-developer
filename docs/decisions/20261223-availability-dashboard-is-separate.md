---
title: Availability dashboard is planned separately
summary: Visibility of harness and repository outages in a dashboard is outside the current roadmap and will be planned separately.
status: accepted
kind: product
updated: 2026-12-23
---

# Availability dashboard is planned separately

## Context

Some incidents are about the harness or access to the repository, not a
failed task. GitHub is not a reliable presentation surface for an outage
that prevents reaching GitHub. The operator intends to cover these
incidents in a separate dashboard plan.

## Decision

Do not design or implement that dashboard in the current stages. Keep the
existing status and logs and the runtime behavior for unavailable services.
The current plans do not require a GitHub ticket or a new notification
channel to present either class of outage. Leave dashboard inputs, alerting,
and delivery to its own plan.

## Alternatives

- Add a dashboard or a second notification system within the retry plan.
- Make an issue in the affected repository the only visibility mechanism
  for its own unavailability.

## Consequences

Recovery and retry tests remain in the current plans. They do not test or
prescribe presentation of these outages in a future dashboard.
