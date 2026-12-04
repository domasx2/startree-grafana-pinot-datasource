# Changelog

## Unreleased

- Fix queries that fail when a `BIG_DECIMAL` column holds a fraction, for example `LEAST(GREATEST(COUNT(*) - 29.0, 0.0), 1.0)` in the multi-stage engine. The value was decoded as an integer, so the whole query failed with `cannot unmarshal "1.0" into a *big.Int`. Table results keep Pinot's exact text; time series read the value as a float.

## 1.1.15

- Fix a backend crash when a query or data source settings payload is `null`.
- **Breaking:** Broker and Controller URLs can no longer contain a username or password, because URLs are stored in plain text. A data source that has them keeps loading, but Save & test and every query return an error until you migrate:
  1. Remove `username:password@` from the Broker and Controller URLs.
  2. Set **Token type** to `Basic`.
  3. Set **Token** to the base64 encoding of `username:password`, for example the output of `printf '%s' 'username:password' | base64`. Pasting the raw `username:password` is rejected by Pinot with 401 Unauthorized.
- Keep upstream response bodies out of the data source health check message; it shows only the status code.
- Use Grafana theme spacing instead of fixed pixel values in the query editors and the PromQL editor.

## 1.1.14

- Build the backend with Go 1.26.11 (GO-2026-6859).

## 1.1.13 (2026-11-18)

- No plugin changes; release validation tooling only.

## 1.1.12 (2026-11-18)

- Fix code-mode panels that ignore the dashboard time range:
  - `$__timeFilter`, `$__timeFilterMillis`, `$__timeFrom`, `$__timeTo` and `$__timeGroup` default to the table's time column when called without a column, so `WHERE $__timeFilter` works.
  - Macro arguments may contain nested parentheses and quoted strings, e.g. `$__timeFilter(DATETIMECONVERT(...))`, and column names may be single-quoted or qualified (`t.ts`).
  - `$__timeFilter` no longer silently compares a non-date-time column in milliseconds: numeric columns and columns not in the selected table's schema (e.g. from a join) get a panel warning, and string columns are errors. Each warning is shown once per panel.
  - Legacy `timeFieldSpec` schemas are supported by the time macros.
  - Panels and the code editor warn when the SQL doesn't use the dashboard time range at all (e.g. hard-coded timestamps). Add `-- $__noTimeRange` to a query that ignores the time range on purpose to hide the warning.
- *Sql Query* variables expand time macros such as `$__timeFilter`; they previously sent them to Pinot unexpanded, which failed. The schema is read only when the SQL uses a time macro.
- PromQL: parse fractional-second timestamps, derive the step from *Max data points* when Grafana sends no interval, align `start` to the step, and support `$__rate_interval`.

## 1.1.11 (2026-11-17)

- Fix backend crashes (nil pointer dereferences) when a time-series label query returns no rows, and when the columns resource is called without a time range.
- Keep request URLs out of logged transport errors. A failed connection no longer logs the full Broker or Controller URL, which could hold a username or token; only the method, path and underlying error are logged.
- Remove the plugin template's placeholder text from the README.
- Use Grafana theme spacing and colors instead of fixed values in the query and config editors. The PromQL editor's highlight colors now follow the light or dark theme.
- Bump `papaparse` to 5.7.1 (CVE-2026-127056, inefficient algorithmic complexity).

## 1.1.10 (2026-11-13)

- Add optional query attribution (off by default). When it's on, each query is tagged with the Grafana user's login and email, with the dashboard and panel or alert rule it came from, and with a per-query `qid` that keeps each id unique. The tag is sent as Pinot's `clientQueryId` option, which lands in the `clientRequestId` column of `system_query_log`, and as a leading SQL comment so it also shows in broker logs. Shared-token deployments can then tell who ran a query. PromQL queries are not tagged.

## 1.1.9 (2026-11-06)

- Send query options in the request body's `queryOptions` field instead of as `SET` statements in the SQL, so they work when `sqlOptionsMode` is `IGNORE` or `REJECT`.
- Add a Query Options editor to code mode.
- The SQL preview shows the SQL sent to Pinot, without the query options.
- Stop logging query text and request URLs at Info level; query text is now logged at Debug level only, and requests log only method, path and status.
- Keep upstream response bodies for non-200 Pinot responses out of logs; they are still shown in the panel error.
- Return an error instead of panicking when a time-series response has inconsistent labels.

## 1.1.8 (2026-10-29)

- Bounds-check INT column values before converting them to 32-bit integers (gosec G115).

## 1.1.7 (2026-10-29)

- Bump `klauspost/compress` to v1.20.3 to address CVE-2026-116591.

## 1.1.6 (2026-10-29)

- Support `FLOAT_ARRAY` columns in query results.
- Resolve Snyk-reported vulnerabilities in Go dependencies and the Cloud Docker image.

## 1.1.5 (2026-10-25)

- Build the backend with Go 1.26.10.
- Make release recovery safer and pin signing tools.

## 1.1.4 (2026-10-24)

- Patch a critical `dompurify` advisory via an npm override.
- Patch dev-dependency advisories for `fast-uri` and `serialize-javascript`.
- Pin CI E2E runners to Ubuntu 24.04.

## 1.1.3 (2026-10-17)

- Upgrade Grafana Go SDK to v0.297.0 and its required backend dependencies, clearing Grafana's SDK-age warning.

## 1.1.2 (2026-10-17)

- Update Go and backend dependencies to address Grafana security findings.
- Keep Go type constraints compatible with Grafana's source scanner and stop release builds when backend compilation fails.
- Replace vulnerable braces with a pinned security fork, update serialize-javascript, and use npm for reproducible dependency identity and builds.

## 1.0.0 (2024-07-23)

Initial release.
