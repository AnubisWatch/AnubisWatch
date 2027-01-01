# Changelog

All notable changes to AnubisWatch will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed

- An incident opened before a maintenance window, or before its monitor or journey was
  paused, went on notifying the next escalation stages. It now waits, and goes on
  afterwards if it is still open.
- Prometheus: `anubis_soul_status` and `anubis_soul_status_count` showed a paused monitor
  at its last result, never showed maintenance (`embalmed`), and lost monitors that run
  less than once a day.
- SQLite engine: looking up the last check of a monitor that was never checked took about
  19 queries instead of 2, which made `/public/status` slow with thousands of monitors.

## [0.6.15] - 2027-01-01

### Fixed

- A paused monitor stayed at its last result on public status pages, badges and widgets: a
  service switched off while it was down was shown as an outage for good. It is now shown
  as unknown, as in the status endpoints, the overview counts and custom dashboards.
- `GET /public/status` reported "operational" for a service that was down when its monitor
  runs less than once an hour; `/status`, `/status.html` and the overview counts had the
  same gap for monitors that run less than once a day.
- `/status.html` said "Degraded Performance" while a new monitor waited for its first check,
  and the status endpoints left out monitors beyond the first 10,000.
- gRPC: a forced check of a slow target, or a write waiting for the cluster, held up
  unrelated calls.

## [0.6.14] - 2027-01-01

### Fixed

- Buttons out of reach in the dashboard: the delete button of a journey on a
  1280-pixel-wide screen, the delete button of a maintenance window on a phone, and the
  export buttons of the reports, which needed sideways scrolling on a laptop.
- `anubis judge <name>` silently checked the first of several monitors with the same name.
  It now lists their IDs and asks for one. `judge` also shows the server's reason when a
  check is refused, and `judge --all` exits with an error when a check could not be run.

## [0.6.13] - 2027-01-01

### Added

- Monitors, journeys, channels and rules defined in the config file carry a "Config file"
  mark in the dashboard that says where to change them. The API lists them at
  `GET /api/v1/config/file-items`.

### Fixed

- The monitor list cut off its pause and delete buttons on a 1280-pixel-wide screen. Long
  targets are now shortened, with the full address on hover.

## [0.6.12] - 2026-12-31

### Fixed

- Monitors defined in the config file were checked but appeared nowhere: not in the
  dashboard, reports or status pages. They are now listed like any other monitor.
- A journey taken out of the config file went on running, and one switched off there was
  still shown as enabled. Monitors and journeys removed from the file are now removed at
  the next start. One left over from an earlier version can be deleted in the dashboard.
- Changes made in the dashboard or API to a monitor or journey of the config file are
  refused with the reason. The file's definition won anyway.

## [0.6.11] - 2026-12-31

### Fixed

- `anubis watch` on a stopped server stored monitors that never run, such as a TCP check
  without a port or an interval of 1 ms, and reported success. It now says what is wrong.
  An option without its value is refused as well.
- API: updating a channel, an alert rule or a journey without `enabled` switched it off,
  so alerts stopped silently. The stored value is kept, as for monitors.
- gRPC: updating the steps of a journey lost their request method, headers, body and
  assertions. A step that keeps its name and type now keeps them.
- gRPC: journeys without a name, steps or targets were stored. They are refused, and
  missing intervals and timeouts get the same defaults as in the REST API. Step settings
  gRPC cannot store (`config`, `continue_on_failure`) are refused instead of ignored.

## [0.6.10] - 2026-12-31

### Fixed

- `anubis souls import --replace` on a stopped server deleted the monitors before it
  looked at the file, so one bad entry lost monitors and the command still reported
  success. Nothing is removed any more unless every entry was saved.
- On a stopped server, `souls import` and `souls add` stored monitors that cannot run,
  added a second copy of monitors listed without an ID, and `--replace` gave those a new
  ID, which cut them off from their history. Both now follow the running server's rules.
- `souls remove <name>` on a stopped server removed the first of several monitors with
  that name. It now asks for the ID, and `souls export` no longer stops at 10,000.
- `souls add` and `souls import`: monitors listed without `enabled` were added switched
  off. They are now on, as in the API. `--config` works in front of the file name.

## [0.6.9] - 2026-12-31

### Fixed

- Signing in opened the overview, whatever page had been asked for. A link to a monitor
  or incident now opens that page after signing in, also with single sign-on and when a
  session has ended.
- Kubernetes: commands run in a pod next to a Service named "anubis", such as
  `anubis health`, could not reach the server, because Kubernetes sets `ANUBIS_PORT` to
  an address there. Values that are not a number are ignored, as the server does.
- The server now warns when `ANUBIS_PORT` is not a number instead of ignoring it silently.

## [0.6.8] - 2026-12-31

### Fixed

- Acknowledging an incident that had just been resolved opened it again and sent a
  second "recovered" notification. It now stays resolved.
- Cluster: when the leader changed while an incident was being acknowledged or
  resolved, the server that took the change could go on showing it as open.
- Cluster: an acknowledgement given on one server while another was just recording a
  recovery reopened the incident, and one given while a new error was being recorded
  could be lost.

## [0.6.7] - 2026-12-31

### Fixed

- A heartbeat monitor turned on again after a long pause, or given a shorter interval,
  reported an outage at once. Its job now gets a full interval for the next ping.
- A rule about a change, such as "from alive to dead", missed one that happened while
  the server restarted or the monitor moved to another cluster server.
- Cluster: when the leader changed while a rule or channel was being saved, the server
  that took the change could go on without it although the cluster had saved it. Saving
  the rule again then made two, and every alert was sent twice.
- A channel that takes only critical alerts was told of an outage but never of its
  end.

## [0.6.6] - 2026-12-31

### Fixed

- A cluster whose leader ran out of disk space could save nothing on any server and
  sent no alerts until there was space again. The leader now hands over to a server
  that can write, and follows it.
- A change made through a cluster server with a full disk left the page waiting until
  it timed out, though the cluster had saved it. It is now refused at once, with the
  reason.
- A cluster server with a full disk wrote about 30 errors a second to its log.

## [0.6.5] - 2026-12-31

### Added

- A server whose disk is almost full says so on the Overview and Cluster pages, in
  the log and to channels with "Also report server problems". A change refused for
  lack of space says why instead of "internal server error".

### Fixed

- A server with a full disk sent no alerts at all, and repeated one every second if
  the disk filled up while it was being sent. Alerts now go out from memory and are
  stored once there is space.
- `anubis souls` on a stopped server and backups without history read the complete
  check history into memory on SQLite.

## [0.6.4] - 2026-12-30

### Fixed

- A cluster server stopped applying changes while it wrote its periodic snapshot of
  all data: about 20 seconds for 330 MB on SQLite. Changes made through that server
  waited or timed out. Snapshots are now written alongside, and faster.

## [0.6.3] - 2026-12-30

### Fixed

- A cluster server cut off from the others while a monitor went down could send the
  alert the others sent as well, and the recovery came twice. A server now writes a
  notification down with the majority before it sends it. Without the majority it
  stays silent and leaves the alert to the server that takes the monitor over.
- A cluster server that died while sending a notification took it along. The server
  that takes over now sends it.
- A change that failed with a timeout because a cluster server was unreachable could
  still be applied once the connection was back, over newer changes. A change that
  waited behind a stuck one also ran far past its timeout.

## [0.6.2] - 2026-12-30

### Fixed

- `anubis souls export` on a stopped server read every check result to find the
  monitors, and a cluster node read its whole log twice at each start to find the
  first and last entry.
- `anubis souls` ignored options it does not know: with `--replace` misspelled,
  `import` merged instead. `anubis banish` took an option for a node's name, and
  `--help` was an error after `anubis cluster token` and `admin reset-password`.
- Response times are compared exactly instead of in whole milliseconds, in alert
  conditions and journey assertions: 10.6 ms is now above a limit of 10.5. Large and
  long decimal numbers in JSON answers no longer lose digits when compared.
- SLA reports decide a budget that is used up exactly the same way every time, and
  percentiles no longer land one step too high on whole ranks.
- Checks made during maintenance no longer count in the uptime and latency summaries,
  and saving the same check result twice counts it once.
- Deleting a channel or rule that could not be removed from storage reported success,
  and it came back at the next restart. It is now an error.
- Alert rules with a negative duration or window, or with "at least" more conditions
  than they have, are refused when saved. In a config file they are a warning.
- A JSON schema with a mistyped `type`, `required` or `enum` let every answer pass.
  A list of types, such as `["string", "null"]`, is now checked.
- DNS checks refuse half-written MX and SRV values instead of ignoring the part they
  could not read, and the monitor form keeps the comma inside an SRV value.
- A check or journey that was stopped, edited or moved to another server while it ran
  no longer records its late result.
- When a server fails, its monitors move only to servers in their allowed regions.
- The host agent understands very long mount lines, device names with spaces and a
  `Retry-After` date, and stops without one last failed push.
- Long messages are no longer cut in the middle of a character.
- The monitor form accepts fractions of a second or minute and no longer rounds
  durations that were set through the API.

## [0.6.1] - 2026-12-29

### Fixed

- `anubis backup create` copied every stored record into memory, check results
  included, before it left most of them out.
- A backup is written, checked and restored without building the whole file in
  memory several times. Creating one with 118,000 check results took about 160 MB
  instead of 380 to 520.
- Status pages, maintenance windows and dashboards were listed in a different order
  each time a page was loaded. They now come oldest first.

## [0.6.0] - 2026-12-29

### Added

- `storage.engine: sqlite` (experimental) keeps the data in an SQLite database on
  disk instead of in memory. With 500,000 records of 450 bytes that took 45 MB of
  memory instead of 600. Existing data is converted at the next start, in both
  directions, and the previous file is kept. The default stays as it was.

## [0.5.30] - 2026-12-29

### Security

- The values a journey uses, such as a password or a session token read from a
  response, are no longer written into its saved runs. They were masked in the
  dashboard and the API, but stood in clear text in the data directory, the
  cluster log and in backups. Runs saved earlier keep them until the retention of
  raw results (`storage.timeseries.retention.raw`, 90 days by default) removes them.

### Fixed

- Each request to `/metrics` read every check of the last 24 hours. The totals now
  come from the hourly summaries, with the same numbers; only hours in which
  a check did not find the monitor up are still read.

## [0.5.29] - 2026-12-29

### Fixed

- Restoring a backup with history took far longer than the backup: with 118,000
  check results it was not done after five minutes, and now takes seven seconds.
- `anubis restore` says what to do about an archive that another server signed.
  `--allow-unsigned` alone does not help on a server that has made a backup itself.
- A backup is written through to the disk before it is reported as finished.
- Every five minutes the server copied all of its minute, hour and day summaries
  into memory: with five monitors it rose from 150 to 450 MB for a moment, and one
  near its memory limit could be killed. It now reads them piece by piece.
- Each view of a status page read the whole history of every monitor on it, about
  0.3 seconds and 95 MB per monitor with 90 days of checks. It now reads the last
  result and the days that it shows.
- With a timezone chosen in Settings, the forms for maintenance windows, status
  page announcements and report periods still took times in the browser's own, and
  so did the hours and days of the charts. They now follow the setting.

## [0.5.28] - 2026-12-28

Read this before you upgrade:

- Automatic node discovery is gone. It never formed a cluster; servers join with
  `raft.join`. A config file that names it still works and logs a warning.
- Incidents are deleted 366 days after they were resolved.

### Added

- `auth.ldap.required_group` limits LDAP sign-in to the members of one group.

### Fixed

- Resolved incidents disappeared from the incident list and from the SLA reports'
  incident figures with every restart or upgrade. They are back, those from before
  this version too.
- `anubis_active_incidents` counted resolved incidents.
- The incident list changed its order with every refresh. The newest is now first,
  and the page shows the last 200 resolved ones.
- The API and the dashboard refused ordinary text with "Invalid characters in
  request": an `Accept: */*` header, a comment in the CSS of a status page, `@@` in
  a password or `select * from` in a request body.
- `anubis necropolis` lists the members with their IDs. Without a running server,
  it, `summon` and `banish` now fail with the reason. They used to report a
  success that changed nothing, or an invented standalone server.

## [0.5.27] - 2026-12-28

Read this before you upgrade:

- A server without a config file now deletes old data like every other server:
  check results after 90 days, from the first start on. Until now it kept
  everything. To keep more, set `storage.timeseries.retention` in a config file.
- Journey runs are deleted with the check results, after 90 days by default.
- A changed admin password in the config file signs the administrator out
  everywhere. An existing account named in `admin_email` becomes an owner.
- Passwords longer than 72 bytes are refused, and an account that still has its
  initial password gets no live events and no gRPC access.
- Headers and variables left out of a map in an API update are removed. The API
  refuses `[REDACTED]` as a value where it has no stored one to use.
- UDP monitors without `send_hex` and HEAD monitors that check the page's text
  are refused: they could never work.

### Added

- Monitors have request headers, a text the page must contain and tags in the
  dashboard. Alert rules can be limited to chosen monitors, a tag or a type.

### Fixed

Sign-in

- Correct passwords with `@@`, `/*` or `<script` in them were refused.
- A password reset by email ends the lockout.
- Single sign-on works right after the provider changes its keys, and with
  providers that only accept HTTP Basic.
- With LDAP, the administrator of the config file can sign in with the local
  password; nobody could manage such a server. A directory that does not answer
  no longer blocks every sign-in.
- The audit log names the client instead of the reverse proxy, and `anubis logout`
  says when the server did not end the session.

Cluster and storage

- One very large record, such as a journey run that extracted a whole page,
  stopped the replication of everything after it on that server.
- The documented cluster examples gave every server a cluster of its own. They now
  join, and `discovery.seeds`, which was never used, is reported at the start.
- `anubis summon` and `banish` show the server's reason for a refusal.
- Stopping a server no longer waits for a long cleanup to finish.

Monitors

- HTTP checks open a new connection each time, so a server that accepts no new
  connections is noticed.
- DNS checks ask the next nameserver when one does not answer. A record that no
  nameserver has is down, and `dnssec_validate` works with `propagation_check`.

Dashboard

- A mistyped current password signed the user out. After a password change, the
  sign-in page says why it is there.
- Changing a monitor's address stored `[REDACTED]` as its secret headers, and a
  monitor with a login in its address lost it when saved.
- Pages showed 0, "Disabled", "No open incidents" or the numbers of the previous
  period for what they did not know. The checks table no longer disappears at each
  refresh, and its cards follow the chosen period.
- Long addresses, invitation links and API keys fit on a phone.

## [0.5.26] - 2026-12-28

Read this before you upgrade:

- Without a config file, `anubis serve` ignored `ANUBIS_ENCRYPTION_KEY` and the
  other documented variables and stored the data unencrypted. Such a server now
  refuses to start on that data while the key is set.
- A config file that was named but cannot be read now stops the start. Until now
  an empty server started on the default port.
- Monitors and journeys in the config file are on unless they say
  `enabled: false`, as documented. Monitors without an `id` get a fixed one, so
  their history starts anew. Copies of a journey left by earlier restarts have
  to be deleted by hand.
- The alert rules API refuses conditions that could never fire.

### Security

- `anubis upgrade` does not pass the environment of the service on to the
  programs it starts as root.

### Fixed

Monitors

- Of the monitors in a config file without an `id`, a standalone server checked
  only the last. Paused monitors were checked again after a restart.
- Healthy services were reported down: gRPC checks with a service name, DNSSEC
  checks, SOA checks, pings with one lost packet, hosts with one dead address,
  pages over 1 MB, and valid EC certificates with `min_key_bits`.
- Broken services were reported up: a dead host when another host answered a
  privileged ping, a removed CNAME, and `expect_contains` on a WebSocket without
  `send`.
- In a cluster, a check that ran while the monitors were reloaded lost its
  result.
- A `Host` header, array paths such as `$.items[0].id`, JSON schemas with a title
  and a banner wait longer than 5 seconds work. "Check now" on a target that
  times out answers with the result.

Alerts

- An alert about a slow service or an expiring certificate was sent as a
  recovery: PagerDuty and Opsgenie closed it, and chats said "Up".
- Limits in the config file, such as `value: "500ms"` or 14 days, were read as 0.
- The recovery also reaches the channels an outage was escalated to.
- With several SMS recipients only one got the message, and one refused email
  address stopped the mail for all.
- A webhook that answers with a redirect no longer counts as delivered, Opsgenie
  alerts are no longer sent again and again, and long or empty texts are no longer
  refused by Discord, Telegram, PagerDuty and Opsgenie.
- An outage that began during maintenance alerts after it. `anomaly` rules
  compare with the monitor's history instead of alerting on every check.
- The documented options `mention_on_critical`, `severity_map`, `priority_map`,
  `subject_template` and `body_template` work. Every rule of the example
  configuration was off.

Dashboard

- Pause and Resume on a monitor's page always failed.
- When the server refuses a change, the form stays open and says why.
- Pages kept saying "Live" but stopped updating on busy servers and after an
  outage of about a minute. A monitor's page updates by itself.
- Lists no longer say that there is nothing yet while they load or when they
  could not be loaded, and paused monitors no longer count as healthy.
- gRPC monitors have a TLS option and journey steps a "Follow redirects" option.
- Status codes such as `200-299` are refused instead of being saved as 200.

Operation

- An accounts file that cannot be read stops the start. The next save used to
  replace it, and with it every account.
- `anubis upgrade` no longer puts back a healthy version when the port is set
  only in the environment of the service.
- A full disk does not keep a server with an intact log from starting, and one
  failed log rotation does not end logging.
- A password with a quote or a backslash works in the container's configuration.
- Misspelled settings are reported at the start and by `anubis config validate`.
- `<command> --help` shows help instead of running the command. `config set`,
  `init`, `watch`, `logs`, `restore` and `admin reset-password` refuse what they
  used to ignore.
- The settings for LDAP and OIDC, the Docker command and the troubleshooting guide
  in the documentation work as written.

Assistants and API

- Assistants connected over MCP got wrong answers: `list_incidents` was always
  empty, the status resource always said "operational", and `list_souls` ignored
  its status filter and left the status out. They now see what the dashboard
  shows. The MCP guide described addresses and tools that did not exist and is
  rewritten.
- `/api/v1/stats` and the MCP `get_stats` tool counted monitors that were never
  checked as down, stopped at 1000 monitors and always gave 0 % uptime.

## [0.5.25] - 2026-12-28

### Fixed

- `anubis upgrade` works when root's umask is strict, such as 077. The service
  user could not run the new version, so the upgrade was undone. The fix is in
  the version that runs the upgrade: from v0.5.24 or older, run
  `umask 022` first.

## [0.5.24] - 2026-12-28

### Changed

- New HTTP monitors follow redirects, so an address that answers 301 and leads
  to a working page is up. The monitor form has a "Follow redirects" checkbox.
  Existing monitors keep their setting; edit one to turn it on.

### Fixed

- When a redirect is why a check fails, the message says so and names where it
  leads.
- The configuration guide gave wrong defaults for `follow_redirects` and
  `max_redirects`.

## [0.5.23] - 2026-12-27

### Added

- A notification channel can also report problems of the AnubisWatch servers
  themselves (`server_alerts`, off by default): one message when a server runs
  low on memory and one when it is over. The memory warning says so when no
  channel does.

## [0.5.22] - 2026-12-27

### Added

- The Cluster page shows the version each server runs, and names the servers
  that still need the update when the versions differ.

### Fixed

- Closing a dashboard tab no longer writes an error to the log.

## [0.5.21] - 2026-12-27

### Added

- The Cluster page shows how much memory each server's data needs and how much
  it may use. The Overview and Cluster pages and the log warn when a server
  comes close to its limit, before it is killed. Prometheus gets
  `anubis_memory_needed_bytes` and `anubis_memory_limit_bytes`. During an update
  servers on an older version show "Unknown".

### Changed

- Without a container or service limit, AnubisWatch now respects the memory of
  the machine.

### Fixed

- The Overview page no longer says "0 monitors" and "Nothing is down" while the
  monitors are still loading or could not be loaded.

## [0.5.20] - 2026-12-27

### Fixed

- One large record, such as a dashboard of 400 kB, no longer stops a cluster
  from accepting changes. The leader could store it and the other nodes could
  not. Updating also frees a cluster that is stuck this way.
- Saving something too large is answered with "too large to save" (413) instead
  of "internal server error".

## [0.5.19] - 2026-12-27

### Fixed

- Cluster nodes with a memory limit are no longer killed when they take, send or
  receive a snapshot. A snapshot was held in memory several times over, and a
  killed node tried again after every restart. A cluster of three with 768 MB
  each and 135 MB of data stopped accepting changes that way.
- AnubisWatch respects the memory limit of its container or systemd service.
  `GOMEMLIMIT` still overrides it.
- A node that receives a snapshot writes only what differs from its own data.

## [0.5.18] - 2026-12-26

### Security

- Theme values of a status page cannot leave the page's style block any more. A
  workspace admin could put a script tag into the public page with them.
- OIDC login refuses ID tokens without an expiry or a signing algorithm, and
  tokens whose algorithm is not the one of the provider's key.
- An email channel with an unknown `tls` value is refused. It was sent without
  encryption. Valid are `auto`, `implicit`, `starttls` and `none`.
- Pinging `0.0.0.0` counts as a private target.

### Fixed

- Status page badges and widgets show active incidents and maintenance, like the
  page does.
- `consecutive_failures` works inside a `compound` alert condition. It never
  matched there.
- WebSocket monitors on an IPv6 address without a port are checked.
- A monitor with the ID of one deleted in another workspace is found again after
  a restart.
- Stopping a cluster node no longer hangs when a change is being applied, and
  waiting writes end at once.
- LDAP and OIDC users see their role in the new workspace right after switching.
- `anubis verdict test`, `judge`, `verdict ack` and `banish` work with names and
  IDs that contain quotes or slashes.
- gRPC treats a user without a workspace as a member of the default one.

## [0.5.17] - 2026-12-26

### Fixed

- Deleting a monitor or a journey closes its open incidents and drops the
  notifications that wait for a channel. The incidents stayed open for good.
  Those left from earlier deletions are closed too, within a minute.

## [0.5.16] - 2026-12-26

### Fixed

- An escalation whose channel is down is kept and delivered when the channel is
  back. It counted as sent and was lost. One that waits is dropped when the
  incident is resolved, or acknowledged where that ends the stage.
- In a cluster only the node that owns the monitor escalates its incident. Every
  node did, so one stage could notify several times.
- An escalation stage whose channels are deleted or disabled no longer stops the
  stages after it.
- An older copy of an incident no longer sets its escalation back.

## [0.5.15] - 2026-12-26

### Added

- The Alerts page and the overview show a channel that accepts no notifications:
  since when, why, and how many notifications wait for it.

### Fixed

- Clusters keep a notification its channel did not accept, and deliver it when
  the channel is back, also when another node has taken the monitor over. Lost
  until now: recoveries, the second channel of a rule when the first one worked,
  and rules on a change of status.
- Clusters no longer send to a dead channel again on every check. Tries to a
  channel that fails are at most a minute apart, on single servers too.
- A send the channel refused no longer uses up its rate limit on a single
  server, which delayed the retry to the next window.
- The overview no longer calls alerts degraded for good after one failed send.

## [0.5.14] - 2026-12-26

### Fixed

- The monitors page no longer slows down as history grows. It read every stored
  check of a monitor to show the last one: 450 ms per monitor with 90 days of
  one check a minute, now less than 1 ms. Saving a monitor, heartbeat monitors
  and `anubis judge` did the same.
- A page of monitors reads only its own monitors from the store, not all.
- The overview counts all checks of the last 24 hours. It stopped at 1000 per
  monitor, so a check every minute was undercounted, and at 1000 monitors.

## [0.5.13] - 2026-12-26

### Fixed

- Every scheduled journey run is stored. A journey that reads values from a JSON
  response skipped runs with the same result as the last, so its success rate,
  its last run and its history were wrong.
- The journeys page reads the last 100 runs of each journey instead of all of
  them: with 90 days of runs, one a minute, 15 ms instead of 650 ms per journey.
- A journey that never ran no longer shows a success rate of 0% or lowers the
  average. A degraded run is shown as such and does not count as failed.

## [0.5.12] - 2026-12-26

### Security

- A dashboard's monitor table returned the monitors' request headers and other
  settings unmasked. A member who may only read could see credentials in them.
  It now returns name, status, type, target and response time.

### Added

- Widgets are chosen from a list (uptime, response time, failed checks, monitors
  by status and more), for all monitors or one, over a chosen period. The form
  asked for the name of a metric, and showed something else when it was wrong.
- Widgets can be edited and moved, and a dashboard's name, description and
  refresh changed. A new dashboard can start from a template.

### Changed

- Dashboard query API: an unknown metric, period or aggregation answers 400.
  `stats` counts monitors in `alive`, `dead` and `degraded`, and checks in
  `checks` and `failures`. Time series hold every bucket of the period, with null
  for the latency of one without checks. `alerts` no longer returns totals of
  other workspaces.

### Fixed

- Dashboards showed wrong uptime: only the newest 100 checks of each monitor
  counted, so a day with 20 hours of outage could read 100%. They now show the
  same figures as the monitor's page.
- A gauge without data says so instead of showing 0%, and a widget that could not
  load shows the error.
- The response time chart drew the number of checks.
- A refresh no longer closes the form being filled in or blanks the page.
- Dashboards fit phones, and more than one row of widgets.

## [0.5.11] - 2026-12-26

### Added

- The journey form sets a step's method, headers and request body, saves values
  from a response for later steps, and names the JSON value or header to check.
  A journey that signs in could only be made through the API or a config file.
- Journey steps can check that a response does not contain a text.
- Alert rules cover journeys. A failing journey opens an incident and notifies
  the rule's channels with the step that failed, and its recovery is reported.
  Until now nobody was told. **After updating, existing rules for all monitors
  also alert for journeys that already fail.** Slow-response and certificate
  rules do not apply to journeys.

### Fixed

- Journeys can be switched off and on in the dashboard. The button failed
  without a message.
- The run history of a journey says why a step failed.
- A journey step can expect a status code other than 200.
- JSON paths work without the leading `$.` and reach into lists
  (`data.items[0].id`). Such a path silently found nothing.
- A step that uses a value an earlier step did not find fails with that reason,
  instead of sending the text `${token}`.
- The API refuses journey durations without a unit: `30` means 30 nanoseconds,
  and every run timed out.
- The manual describes journeys as they work.

## [0.5.10] - 2026-12-25

### Fixed

- Status page subscribers get one email per outage. A service covered by
  several alert rules sent one for each rule.
- In a cluster, subscribers are still told about an outage that starts while a
  new leader is being elected.

## [0.5.9] - 2026-12-25

### Fixed

- Planned maintenance no longer lowers the uptime on a status page. Checks
  inside an active window are left out, as SLA reports already did, also for
  past days as long as their hourly figures are kept.

### Changed

- The pages a visitor sees after subscribing, confirming or unsubscribing link
  back to the status page.
- The manual says what subscribers are emailed about, and that outages need an
  alert rule.

## [0.5.8] - 2026-12-25

### Fixed

- The status page's light theme can be read: descriptions, response times,
  uptime figures and the borders of the cards were white on white.
- The uptime chart of a status page draws one bar per day. It drew one per day
  and service, and grew wider than the page from the third service on.
- The address suggested for a new status page follows the whole name. It
  stopped at the first letter that was typed: "Acme" became `/status/a`.
- A status page that cannot be saved says why, for example that its address is
  taken. Nothing happened before.
- A wrong status page password is reported to the visitor.
- `/status/<address>/feed.xml` returns the documented RSS feed instead of the
  page, and the page links it.
- The Maintenance page shows a recurring window as active during every
  occurrence, not only the first, and a one-time window that is over as ended.
- Failing to switch or delete a maintenance window shows an error.
- A service under maintenance is no longer called "Degraded" on the Status
  Pages screen.

### Changed

- A status page says "Partial Outage" unless every service is down, and
  "Maintenance in Progress" instead of "All Systems Operational" during
  maintenance. The `status` values in its JSON are unchanged.
- Services on a status page line up in columns and fit on a phone.
- A visitor who is not signed in gets a page with a sign-in link on private
  status pages.

### Added

- Status pages can be taken offline in the dashboard, and their cards show
  whether they are private or password protected.
- Maintenance windows list the services they cover, and a new one starts with
  the next full hour filled in. The API returns `active` with each window.

## [0.5.7] - 2026-12-25

### Fixed

- Backups hold every user account with its password and roles. They held only
  the administrator's password, so after a restore no other member could sign
  in. **Make a new backup after upgrading:** older archives cannot be completed.
  Restoring one now keeps the passwords the server knows and tells which
  accounts are affected.
- A backup from a cluster holds the accounts of the cluster. It held those the
  node had before it joined.
- `anubis backup create` and `anubis restore` refuse an unknown option. A
  misspelled `--include-history` made a backup without history, and a misspelled
  `--skip-…` was restored anyway.
- `anubis restore` says to stop the server when it runs, instead of asking to
  sign in, and explains which passwords apply afterwards.
- `anubis backup create --output` creates a missing directory and accepts an
  existing one. `anubis backup info` accepts a path, and `anubis backup list`
  shows complete file names.
- docs/BACKUP.md describes steps that work. Its recovery steps used files that
  AnubisWatch never had.

### Security

- Backups of a cluster no longer contain login sessions and password-reset
  tokens.

## [0.5.6] - 2026-12-25

### Fixed

- Editing an email or SMS channel in the dashboard, or switching it off and on,
  stored a placeholder as its recipients and reset the SMTP port, so it stopped
  delivering. A channel damaged this way needs its recipients and port entered
  again; saving one with a placeholder left in it is now refused.
- A monitor that fails again soon after its recovery notice alerts at once. The
  second outage waited for the rule's cooldown (5 minutes by default), so the
  last message said the service was up while it was down.
- A failed channel test says why, such as a refused password or a closed port,
  instead of "internal server error".
- `anubis verdict test` accepts the channel name, as its help says.
- Channels and rules are listed in a stable order.

### Security

- A stored SMTP password or ntfy token is no longer kept when the server
  address of its channel changes; it has to be entered again.

### Changed

- Those who may edit channels see the settings that hold no secret, such as the
  SMTP server and the recipients. Other members see no values, as before.
- Email, Slack, Discord and Telegram messages say "Monitor" and "Up"/"Down"
  instead of "Soul" and "alive"/"dead". Update mail filters that match the old
  subject (`[dead] …` is now `[Down] …`).

## [0.5.5] - 2026-12-25

### Fixed

- The state shown in the sidebar follows a failing monitor within seconds. It
  could say "All systems healthy" for a minute after a failure.
- Public status pages say "Operational" and "Down" with a coloured dot instead
  of the internal terms `alive` and `dead`, and show no response time for a
  service that is down.
- A monitor without a successful check shows no average response time. It was
  shown as "0ms, Fast".
- The Create button of the monitor form is always in view.

### Changed

- A website can be added in the dashboard without typing `https://`.
- Messages about blocked private addresses no longer start with "SSRF
  validation failed".

## [0.5.4] - 2026-12-24

### Fixed

- A target whose name could not be looked up was marked dead at once, without
  the configured retries, and with a message about SSRF protection. It is now
  retried like any other failure and reported as `cannot resolve hostname`.
- `anubis souls export|import|add|remove` and `anubis export souls` work while
  the server runs. They failed because the server holds the data directory.
  Import and add match monitors by ID, then by name; `import --replace` updates
  a match in place, which keeps its history.
- `anubis watch` and `anubis judge` show why the server refused a request.
  They blamed the data directory and asked for a login that was already done.
- `anubis watch example.org` adds a website and `anubis watch host:port` a TCP
  check. An unknown `--type` is an error; it silently became an HTTP check.
- `anubis necropolis` says so on a server that is not in a cluster.
- `anubis souls export --output` writes a file only its owner can read, because
  it contains the monitors' credentials.

### Added

- `anubis souls list`

## [0.5.3] - 2026-12-24

### Changed

- An open incident records a failed check only when its status, severity or
  message differs from the last recorded one. Equal checks rewrote the whole
  incident each time, and pushed real changes out of its list of 50 events.
  Every check remains in the monitor's history.

## [0.5.2] - 2026-12-24

### Fixed

- Cluster: memory and disk use grew by hundreds of MB while a monitor stayed
  down, until nodes with little memory were killed again and again. Each failed
  check replicates the whole incident, and the Raft log was compacted by its
  number of entries only. It is now also bounded in bytes. A node that is
  already killed at start needs more memory once, for its first start with this
  version.
- Disk space of deleted data is reclaimed according to what is still stored.
  It was reclaimed only once the file reached twice its size at start.
- Cluster: after the leader's network or server failed without closing its
  connections, API requests on the other nodes waited 7 to 40 seconds although
  a new leader was elected within 2. They now move to the new leader at once.
- Cluster: a follower behind on many large entries could not catch up, because
  one request exceeded the size limit between nodes.

## [0.5.1] - 2026-12-23

### Fixed

- The API and gRPC accepted an alert rule naming a channel that does not exist.
  Such a rule opened incidents and notified nobody. It is refused with 400.
- The dashboard marks a rule whose channel was deleted, and names the rules that
  use a channel before deleting it.

## [0.5.0] - 2026-12-23

### Changed

- The dashboard names its pages plainly: Overview, Monitors, Checks, Alerts,
  Incidents, Maintenance, Reports, Journeys, Dashboards, Cluster, Status Pages,
  Settings. The Egyptian names stay beside them as decoration. Addresses, the
  API, the CLI and configuration files are unchanged.
- A new installation shows three steps: add a monitor, add a notification
  channel, choose when to be alerted.
- The overview lists monitors with problems first.
- The alert rule form asks only for what the chosen condition needs, in its own
  unit. A new rule starts as "Monitor is down, 2 checks in a row".
- Incidents show the cause, the rule's name and how long they lasted, link to
  the monitor, and update by themselves.
- The Cluster page shows the commands that set up a cluster. Clustering remains
  experimental.
- A failed HTTP check says "HTTP 503, expected 200" instead of
  "status_code: expected [200]".
- Tables and forms fit phones, and the light theme is readable throughout.

### Added

- `GET /api/v1/stats/activity`: checks, failures and response time per hour for
  the whole workspace. The overview's charts use it and cover 24 hours; they
  covered only the most recent results.

### Fixed

- Switching a rule on or off, or editing it, in the dashboard replaced any
  condition the form cannot show (such as a status change or recovery) with
  "response slower than 0 ms", which alerted on every check. Such conditions are
  now shown and kept. Check rules you switched or edited in the dashboard that
  were created through the API or configuration.
- Certificate rules created in the dashboard started from a threshold of 5000
  days.
- SLA reports counted time before a monitor was added as downtime when its
  first checks failed.
- A monitor's page showed "Active" while it was down, and 0% uptime in green.
- The Checks page offered 7 and 30 days, but only ever had the last 24 hours.

## [0.4.1] - 2026-12-23

### Fixed

- After a notification channel was unreachable for a while, it receives only the
  latest reminder of an ongoing outage, and every change of status. It received
  one reminder per cooldown: with the default 5 minutes, up to 288 a day for
  each monitor that was down.

## [0.4.0] - 2026-12-23

### Added

- On a standalone node, rule, recovery and flapping notifications are stored
  with their incident and retried until the channel accepts them, across
  restarts. They used to wait in memory and were lost with the process.
  `/metrics` reports the pending and failed counts.
- A rule with auto-resolve sends one recovery notification when it resolves an
  incident.
  A notification still undelivered after 24 hours, or whose channel was
  deleted, is dropped with a warning in the log.

### Fixed

- Restarting or upgrading a standalone server during an outage no longer sends
  the same alert again: the rule's cooldown survives the restart.
- An incident keeps the event that opened it and the 49 most recent ones. Every
  failing check added one and rewrote the whole incident, so a long outage used
  more disk and memory with each check.

### Documentation

- The API reference says what `POST /api/v1/workspaces` does: it creates the
  record of the workspace you are signed in to, not an additional workspace.
  AnubisWatch has no way yet to add a second one.

## [0.3.11] - 2026-12-23

### Fixed

- **Workspaces other than `default` keep alerting after a restart.** Their
  alert channels and rules were not loaded at start, upgrades included, so
  they sent nothing until each channel and rule was saved again.
- When the cluster leader changes while a change is being saved, the API no
  longer says "retry shortly": the change may have been saved, and repeating it
  could create a second rule or monitor. The answer has the code
  `outcome_unknown`.

## [0.3.10] - 2026-12-23

### Fixed

- **The first node's accounts are the cluster's.** Until somebody signed in,
  the cluster had no accounts, and the first login attempt on a node that had
  joined made that node's own accounts the cluster's: the administrator could
  no longer sign in anywhere. If this happened to you, sign in with the
  `admin_password` from `/etc/anubis/anubis.json` of a joined node and change
  the password.
- **In a cluster, wrong passwords lock out only the address they came from**, as
  on a single server. Five wrong guesses from anywhere locked the account for
  everybody for 15 minutes.
- The admin password generated by `anubis init` and `install.sh` always meets
  the password policy. About 1 in 100 did not, and the new server did not start.

## [0.3.9] - 2026-12-23

The first published release with these changes: v0.3.8 was tagged but never
released, because its dependency check failed.

### Added

- `install.sh` sets up a working server on Linux: an `anubis` user, a config
  with a generated password, and a systemd service that starts at boot. Run
  again, it upgrades the installation. `scripts/install.sh`, whose service
  used a user it never created, is gone.
- `anubis upgrade` installs a newer release: it verifies the checksum, copies
  the data directory, restarts the service and waits until the new version is
  ready. Otherwise it puts the previous version back, and on a standalone node
  the data too. `--check` only reports.
- `anubis cluster init` and `anubis cluster join` turn installed servers into a
  cluster; `ANUBIS_JOIN=<token>` makes the installer join in the same step.
- `anubis backup create` works while the server runs.

### Fixed

- A server that became the first node of a cluster kept the data it already
  had to itself: other nodes never received it, and it was gone with the next
  leader. It is now part of the replicated state, and joining nodes start from
  it. In a cluster set up by an earlier version, save such a monitor once more
  on the node that has it to replicate it.
- **Clusters form with the documented commands.** A node binding `0.0.0.0`
  announced exactly that: joins were refused, and a bootstrap node started but
  followers could not reach it, so they refused every login with 503. Nodes now
  announce a detected address (`--advertise-addr` or the new
  `ANUBIS_ADVERTISE_ADDR` sets it), and members learn the real address of a node that an
  older version recorded as `0.0.0.0`, so an affected cluster repairs itself
  once every node runs this version. The compose cluster profiles set it.
- `/ready` answers 503 while a cluster node has not joined, sees no leader or
  cannot reach it. It used to answer 200 while the node refused every login.
- The dashboard no longer shows the login page when the server is busy or
  restarting (429, 5xx, no answer): it waits and continues the session.
- The sidebar shows the real overall state. It was a fixed "99.9% uptime".
- The dashboard fits phone screens; pages were wider than the viewport.
- "Breathing" on the Essence page counts healthy souls, not enabled ones.
- `anubis status` reports a running server, its readiness and its soul counts
  instead of "server may not be running".
- `GET /api/v1/souls` reports the real `pagination.total` (it was always 0).

### Security

- Dashboard and build dependencies with known vulnerabilities are updated,
  `es-toolkit` and `cross-spawn` among them, and every pull request now checks
  for them.
- Built with Go 1.27.5 and `golang.org/x/net` 0.64.0, which fix the standard
  library and HTTP/2 vulnerabilities GO-2026-7037 to GO-2026-7052.

### Changed

- The general API rate limit is 600 requests a minute per IP address (it was
  100, which a person clicking through the dashboard used up in seconds) and
  1200 per user. Limits for logins and sensitive operations are unchanged.
- List endpoints cap a `limit` above the maximum at the maximum instead of
  silently returning the default page of 20.

## [0.3.7] - 2026-11-30

### Added

- TCP souls can run a credential-free PostgreSQL or MySQL handshake
  (`tcp.protocol: postgres | mysql`, a "Handshake" selector in the dashboard)
  instead of only checking that the port is open. No credentials are stored and
  no query is run. Verified against real PostgreSQL 19 and MySQL 8.4
  containers; see `docs/service-checks.md` for what it proves and its small
  side effects on a MySQL server.

### Documentation

- `docs/service-checks.md`: checking Redis (and other one-line services) with the TCP `send`/`expect_regex` fields, with the Redis recipe verified against a real container.

## [0.3.6] - 2026-11-29

### Added

- The soul page shows a Locations table when more than one prober reports
  (`necropolis.distribution.redundancy` above 1): each prober's result, latency,
  region, whether it is the primary and whether its result is stale, with a note
  when the probers disagree. Completes the per-location view requested in #32.

### Changed

- A host agent sample is now stored with one replicated write instead of two:
  the sample state and the ping record travel in a single Raft log entry. With
  the judgment that is two writes a sample (it was three), which lowers the
  consensus load of large agent fleets by a third.

## [0.3.5] - 2026-11-29

### Added

- The dashboard can create and edit host agent souls. On a heartbeat soul, a
  "Watch this server's CPU, memory and disk" box reveals warn and crit
  thresholds for CPU, memory and disk and how long CPU and memory must stay over
  a level. Unticking it on an existing soul removes the agent block; settings
  only the API can set (a per-metric `for` on disk) survive an edit.
- Host resource history. Every agent sample's judgment now carries its CPU,
  memory, swap, load and per-mount disk readings, and
  `GET /api/v1/souls/:id/metrics?range=1h|6h|24h|7d` returns them as 120
  average-and-peak buckets (gaps stay gaps). The soul page of a host agent shows
  four charts (CPU, memory and swap, disk per mount, load) with a range picker
  and a prompt to start the agent when no sample has arrived. History lasts as
  long as raw judgments are kept (`storage.timeseries.retention.raw`, 90 days by
  default) and adds no storage or Raft writes of its own.
- Host agent, server side (ADR-010, step 1). A heartbeat soul with an `agent`
  block (`cpu_percent`, `memory_percent`, `disk_percent`, each `warn`, `crit`
  and `for`) accepts resource samples at `POST /api/v1/agent/:token`, using the
  same token as a heartbeat. A sample counts as a ping, so a silent host is
  judged dead like any heartbeat. A metric held at or above `warn` for `for`
  makes the soul `degraded`, at or above `crit` makes it `dead`, with a message
  naming the metric and mount; alert rules, channels and the status page work
  unchanged.
- `anubis agent` (Linux): reads CPU, memory, swap, load and per-mount disk
  usage from `/proc` and `statfs` (no cgo, no dependencies) and pushes a sample
  every `--interval` (5s to 5m, default 15s) to the server. It makes outbound
  HTTPS requests only, never exits on a network error (exponential backoff,
  honours `Retry-After`) and takes its token from a file or the environment,
  never a flag. `--print` shows one sample, `--once` checks connectivity.
  Disk usage matches `df`. A hardened systemd unit is in
  `deploy/systemd/anubis-agent.service`; see `docs/deployment/host-agent.md`.

### Dependencies

- `lucide-react` 1.79.0, `react-router-dom` 7.18.7, `recharts` 3.11.1,
  `typescript-eslint` 8.74.0, `@types/react` 19.3.1, and
  `github/codeql-action` 4.39.5.

## [0.3.4] - 2026-11-26

### Added

- `necropolis.distribution.quorum` (`majority` default, `any`, `all`) and
  `necropolis.distribution.min_down` set how many redundant probers must report
  a soul dead before it is `dead`, e.g. `redundancy: 5` with `min_down: 3`
  pages only when three locations agree. The default is the strict majority it
  has always been. Short of the threshold the soul stays `degraded`, and the
  threshold never exceeds the probers that answered, so silent peers cannot
  hide an outage. The judgment's message now names the probers that saw the
  soul down. Unknown values and a `min_down` above `redundancy` are rejected at
  startup. Part of the location quorum requested in #32.
- `GET /api/v1/souls/:id/locations` lists the latest result of every prober of
  a soul (status, latency, region, whether it is the primary and whether it is
  older than two check intervals). With `necropolis.distribution.redundancy`
  above 1 each prober appears; otherwise the list holds the one prober that
  stored the latest judgment. Secondary probers' votes now record their probe
  latency and region (older votes still read). First step of the per-location
  view requested in #32.

## [0.3.3] - 2026-11-22

### Fixed

- Deleting a soul now also removes its heartbeat state and the votes of its
  secondary probers. Before, those records stayed in storage forever, on a
  single node and across a cluster. Deleting `soul-1` never touches `soul-10`.

### Dependencies

- `golang.org/x/crypto` 0.59.0, `golang.org/x/net` 0.63.0, `golang.org/x/text`
  0.44.0, `lucide-react` 1.74.0 and the rest of the web minor/patch group,
  `actions/setup-go` 7.1.0.

## [0.3.2] - 2026-11-21

### Fixed

- The 503 for an authentication outage (0.3.1) now covers the rest of the
  surface. gRPC unary and stream calls answer `Unavailable` instead of
  `Unauthenticated`; password reset confirmation, password change, logout and
  workspace switching answer 503 + `Retry-After`. Before, a reset during an
  outage could be reported as an invalid token (400) and a client would drop
  a session that was still valid.

### Changed

- Container images are now built with a fresh `apk upgrade`. The layer used to
  be served from the CI build cache, which kept the Alpine package set of the
  day it was first built: a CVE fixed in Alpine's repository later still
  appeared in the scanned image although a clean build was free of it. The
  images are rebuilt with current security updates on every run.

### Dependencies

- `jsdom` 31.0.0 and the `web-minor-patch` group (dashboard dev dependencies),
  `golang.org/x/sys` 0.50.0, and the GitHub Actions group.

## [0.3.1] - 2026-11-11

### Fixed

- In a cluster, a request made while the nodes could not prove quorum (a leader
  change, a member joining or a partition) was answered `401 invalid token`, and
  a login `401 invalid credentials`, although the session and the password were
  fine. Clients treat 401 as "logged out", so users were signed out by a passing
  outage. Such failures now answer `503` with `Retry-After`; `401` is only for
  credentials that really are invalid. Live WebSocket/SSE streams still close
  when they cannot re-verify their token, so a partitioned node never keeps a
  possibly revoked session open.

### Changed

- `anubis judge` prints the reason under every dead soul (the newest judgment's
  message). A soul pointed at a private address used to show a bare `dead`; it
  now names `security.allow_private_targets` and how to allow the target.

### Security

- Go 1.27.4 (toolchain, builder image and CI): `net/http` in Go 1.27.3 has
  GO-2026-6859, which failed the vulnerability gates. The v0.3.0 image was built
  with 1.27.3.
- `golang.org/x/crypto` is pinned to the commit that fixes GO-2026-5932
  (`x/crypto/openpgp`). AnubisWatch does not import that package; the pin only
  satisfies the image scan until a tagged release carries the fix.

### Dependencies

- `google.golang.org/grpc` 1.85.0, the dashboard's minor/patch group, and the
  GitHub Actions group.

### Tooling and tests

- `hasoak -partition` run directories default to `/var/tmp` and are checked for
  traversal by the per-node uids (the first real runs failed to exec).
- The dashboard E2E job installs Chromium without apt when the runner's package
  mirror is unreachable.
- Flaky tests fixed: a follower's first login in cluster tests retries until
  the user directory replicates, the cluster POST helper retries the API's own
  503 "leader unavailable", and the Raft forward-cluster helper rebuilds on
  fresh ports when a reserved port is taken.

## [0.3.0] - 2026-10-31

### Redundant probing

- `necropolis.distribution.redundancy` was parsed and ignored. Above 1, each
  soul is now probed by that many distinct live nodes; the primary stores a
  single judgment whose status is the quorum of its own result and the other
  probers' votes, so every reader and alert rule sees one stream. Details and
  limits: docs/adr/adr-009-redundant-probing.md. `hasoak -redundancy 2`
  checks that every prober is active.

### HA soak can inject real network partitions

- `scripts/hasoak -partition` (root only) cuts a running node's Raft traffic
  in both directions with iptables while its HTTP port stays reachable; each
  node then runs as its own uid so its outbound loopback traffic can be matched.
  Rules are removed after every fault and on exit. Without root it refuses to
  start. HA stays labelled experimental until this has passed.

### Shared escalation policies work

- `verdicts.escalation` parsed but did nothing (startup only warned). A rule
  now uses a shared policy with `escalation: {name: <policy>}`; unknown
  names, unnamed or duplicate policies and policies without stages fail
  config validation.

### Restores refuse archives they cannot verify

- `anubis restore` refused a tampered signed archive but restored the same
  archive once its `signature` field was removed (checksums are unkeyed), and
  restored signed archives on a node without the backup key, with only a
  warning the CLI never printed. Both are now refused with
  `ErrUnauthenticatedBackup`; `--allow-unsigned` restores them deliberately
  (pre-signature archives, trusted sources). A wrong signature is always
  refused. Plain archives are also checked against their legacy
  `<archive>.key` sidecar, like encrypted ones.
- **Upgrade note:** restoring onto a fresh node needs the original node's
  backup key (`<data>/backup.key` or `ANUBIS_BACKUP_ENCRYPTION_KEY`).

### HA: restarted nodes rejoin in seconds

- Found by the HA soak: once a snapshot existed, every restart rewrote the
  node's whole store from it, deleting and re-writing each key with its own
  fsync — minutes for a real dataset, during which the node did not start
  its Raft transport. A node whose durable store already applied past the
  snapshot now skips the rewrite (its persisted `lastApplied` proves the
  state is there). Installing a snapshot sent by the leader, which must
  replace the store, now does it in batched frames.

### HA: log compaction no longer stalls the cluster for a minute

- Found by the HA soak: after a snapshot, compaction deleted every compacted
  log entry with its own fsync while holding the Raft mutex. With ~8000
  entries that took close to a minute, during which the leader sent no
  heartbeats and followers answered no AppendEntries; writes waited 35–70 s
  and the leader finally stepped down. Compacted entries are now deleted
  after the mutex is released, in batched tombstone frames (replayed exactly
  like DELETE entries, also by older versions).
- The size estimate for batched WAL frames now counts keys, the double
  base64 encoding and encryption overhead; a 5000-entry log append no longer
  exceeds the frame limit.

### HA: followers catch up 3–4× faster

- Found by the HA soak: a node restarted or paused under load drained its
  backlog at 12–22 log entries per second, because every log entry, every
  command of a replicated batch and every replicated judgment was its own
  fsynced WAL write. Linearizable reads on that node waited for it, so its
  API stayed slow for a minute or more.
- Appended log entries, runs of plain writes in a batch, and runs of
  replicated judgments (with their summaries) are now written as single WAL
  frames. Judgments and summaries end up exactly as when saved one by one;
  a replayed batch still counts nothing twice. Measured catch-up: 37–61
  entries per second on the same disk.
- The applied index is now persisted once per apply pass (at most every
  256 entries) instead of after every entry, which was a second fsync per
  entry. Found by a 2-hour soak: at ~2500 monitors a restarted follower
  stayed seconds behind the leader, and its API with it. After a crash the
  entries past the persisted index are applied again, which is safe: plain
  writes converge, command handlers are idempotent, and the shared
  authentication compare-and-set is guarded by a growing revision.
- Authentication on a follower waits only until it applied the last write
  to the shared auth state, not everything the leader committed. A node
  catching up on judgments after a restart answered every authenticated
  request in 5–9 s until it had caught up; it now answers at once. A leader
  running an older version ignores the narrower request and answers as
  before.

### HA: Raft snapshots are files, not in-memory records

- Raft snapshots were stored as CobaltDB records, so the in-memory tree (and
  its WAL) held a second full copy of the state machine. They now live in
  `<data>/raft-snapshots/` as framed files — encrypted per frame with the
  storage key when encryption is on, with frame order and completeness
  authenticated — and `meta.json` is replaced atomically once a snapshot is
  complete. A snapshot written by an older version stays readable and is
  removed by the first new snapshot.

### HA: authentication no longer writes to Raft on every request

- Found by the new HA soak (`scripts/hasoak`). In cluster mode every
  authenticated request ran its quorum barrier as a Raft write (a barrier
  key, fsynced on a quorum) while holding the authenticator's mutex, and
  re-imported the whole shared auth state. On a follower that was catching up
  after a pause, each barrier waited out its 5 s timeout and every other
  request queued behind it: the node's API, `/api/v1/cluster/status`
  included, answered after 20–30 s.
- Followers now get a linearizable read point from the leader with a new
  `read_index` forward (ReadIndex: the leader confirms its leadership and
  answers its commit index; nothing is appended), then wait to apply up to
  it. A leader too old to answer gets the old write barrier, so rolling
  upgrades keep working.
- Concurrent requests share one barrier, it runs outside the mutex, and the
  shared state is imported only when its revision changed.

### Dashboard branding is applied

- `dashboard.branding` parsed but did nothing (a startup warning said so).
  The title and logo now appear in the sidebar, on the login page and in the
  browser title, and `theme: dark|light` is the default for viewers who
  have not chosen one (`auto`, the default, keeps the dashboard's own). It is served publicly by `GET /api/v1/branding`. Config validation
  rejects a logo that is not an `https://` URL or a `/` path, an unknown
  theme, and titles over 64 characters.

### Private status pages accept API keys

- `X-API-Key` on a private status page was a stub that refused every key.
  It now accepts an `anb_` API key of the page's workspace; other values,
  session tokens included, are refused through that header.

### WAL checkpoints no longer stall writes

- A checkpoint held the write lock while it serialized and fsynced the whole
  live dataset, so every write — judgments included — waited for the full
  rewrite. The snapshot is now written without the lock; the lock is retaken
  only to carry over the writes made meanwhile (copied verbatim from the old
  log's tail) and to rename the new log into place. A checkpoint that races a
  rewrite or truncation is abandoned and retried later.

### Flap state after a longer outage

- A new runner looked for the soul's last judgment only two intervals plus a
  minute back, so after a longer outage a flapping soul lost its flag and its
  owed `flapping_stopped` notice. When that short lookup finds nothing and flap
  detection is on, the runner now looks back over the flap window.

### ICMP souls on Kubernetes

- Unprivileged ICMP uses ping sockets, which Linux allows only for groups in
  `net.ipv4.ping_group_range`. Docker opens that range by default, but many
  Kubernetes runtimes do not, so every ICMP soul was judged dead with a bare
  "permission denied". The Helm chart and `deploy/k8s` manifests now set the
  pod-scoped safe sysctl, and the judgment message names the sysctl.

### WebSocket per-user limit and duplicate session checks

- Concurrent handshakes of one user could exceed `maxConnsPerUser`: the slot
  was counted only once the connection was registered, after the client had
  already seen the upgrade succeed. The slot is now reserved before the
  upgrade.
- The dashboard checked the session (`/auth/me`) three times per page load
  (App, Header, Sidebar), spending the per-IP rate budget; concurrent checks
  now share one request.

### Dashboard fields the API never sent, and null dashboard widgets

- `POST`/`PUT /api/v1/dashboards` without a `widgets` array stored and
  returned `"widgets": null`, and the dashboard detail page crashed on it.
  Create and update now store `[]`, list and get serve `[]` for records
  stored with `null` (the stored record is not rewritten), the spec declares
  `widgets` a non-null array, and the dashboard client reads a `null` from an
  older server as `[]`.
- Maintenance windows always send `description` (`""` when unset) instead of
  omitting an empty one; the spec lists it as required.
- Status page list, get, create and update responses carry
  `subscriber_count`: the number of confirmed email subscribers, counted
  server-side in one scan (pending subscriptions are not counted, no address
  is returned, and only pages of the caller's workspace are served). The
  Status Pages view shows it per page and in total, and no longer sends the
  `subscribers` field it used to invent on save.
- The Judgments view showed a "Purity" score the backend has never had (it
  always read 0). The column is now the judgment's `status_code` (— when the
  check type has none), the "Avg Purity" card is a p95 latency from
  `duration`, and the CSV export's `purity` column is `status_code`.
- Soul detail rendered the interval as `{interval || weight}s` from a field
  the API does not send; interval and timeout now render as compact
  durations (`30s`, `1m`, `5m`, `1h 30m`, `500ms`).

### Dashboard API types generated from the OpenAPI spec

- `web/src/api/schema.generated.ts` is generated from
  `internal/api/openapi.yaml` by `openapi-typescript` 7.13.0 (pinned
  devDependency, offline). `pnpm run gen:api` regenerates it;
  `pnpm run check:api` fails when it is stale and runs in the `test-frontend`
  CI job (followed by a new `tsc --noEmit` step) and in `make dashboard`
  (`make dashboard-api-types` / `make dashboard-check-api` run them alone).
- The dashboard's API types (`web/src/api/client.ts`, `reports.ts`,
  `hooks.ts` and the Journeys, Incidents, Maintenance, Settings, Login and
  status-page incident views) now derive from the generated types; the
  presentation mappings (alive/dead to the UI status words, durations to
  seconds, rule and theme reshaping) keep their behaviour but are typed
  against the spec, so a renamed field or a new status fails `tsc`.
- OpenAPI fixes found on the way, each checked against the Go handlers:
  `Judgment` documented `latency_ms`/`error`, which the API never sent (it
  sends `duration` in nanoseconds, `message`, `status_code`, `jackal_id`,
  `region`, `details`, `tls_info`, and `embalmed` status); `Soul` lacked the
  tcp/udp/dns/smtp/imap/icmp/grpc/websocket/tls blocks, `last_check`,
  `latency` and `has_secrets`, and `SoulCreate` typed those blocks as empty
  objects; the journey list omitted `step_count`, `last_status`, `last_run`,
  `avg_duration` and `success_rate`; journey runs, incidents, workspaces,
  dashboards, maintenance windows, the paginated `/channels` and `/rules`
  lists and the stats `alerts` block had no response schema; alert channel
  `config` and status page `theme`/`groups` were untyped; `ClusterStatus`
  lacked `commit_index` and `User` lacked `api_key_id`. Response schemas now
  list `required` fields and `nullable` ones, and
  `TestOpenAPIResponseSchemasMatchGoTypes` checks both against the Go
  structs (a required field must never be omitted, and a required slice,
  map or pointer must be nullable unless the server guarantees a value).

### Confirmation retries and flap detection

- Souls accept `retries` (0–5, default 0) and `retry_interval` (default 5s,
  ≥ 100ms and shorter than the check interval). A failed check is re-run up
  to `retries` times before the soul is recorded dead; exactly one judgment
  is stored per scheduled check, with `details.attempts`. The concurrency
  slot is released while a retry waits, retries stop at the next scheduled
  check or on cancellation, and heartbeat souls and manual checks do not
  retry. `retries: 0` keeps the previous behaviour.
- Flap detection (`probe.flap_detection`, per-soul `flap_detection`; off by
  default, threshold 5 changes in 10m): a flapping soul's judgments carry
  `details.flapping`, soul payloads (REST, WebSocket, MCP) carry
  `"flapping": true` beside the unchanged `status`, and alert rules pause
  for it. Each covering rule sends one `flapping_started` and one
  `flapping_stopped` notice (new `kind` field on alert events, deduplicated
  separately from status alerts); PagerDuty/Opsgenie do not treat a
  "flapping started" notice as a recovery. Flapping also ends after
  `threshold` steady checks, and on stabilizing rules compare against the
  pre-flap status (`details.flap_baseline`), so a soul that went hard down
  while flagged still opens an incident and one that recovered resolves.
  New runners restore flap state from the latest stored judgment, so an
  interval change or owner move neither drops the flag nor the "stopped"
  notice. gRPC `Soul.retries` and
  Create/UpdateSoul `retries` are now wired.
- Dashboard: Retries, retry interval and flap settings under an "Advanced"
  disclosure on the soul create/edit forms; a "Flapping" badge on the soul
  list and detail page. CLI: `anubis watch --retries N --retry-interval D`.

### SLA reports and judgment export

- `GET /api/v1/reports/sla` (+ `.csv`): availability, failed checks,
  estimated downtime, incident count and MTTR, p50/p95/p99 latency and, with
  `target`, the error budget, per soul and per workspace over any period up
  to the retention horizon (at most 1,830 days). Whole hours and days are read
  from the time-series rollups, so 90-day and 1-year reports do not scan raw
  judgments. Maintenance windows (including recurrences) are excluded time.
  Requires `judgments:read`.
- `GET /api/v1/souls/:id/judgments/export?format=csv|ndjson`: streams a
  soul's judgments oldest first, an hour of storage at a time, clipped to
  raw retention and capped by `limit` (default 100,000, max 1,000,000; the
  `X-Export-Truncated` trailer says when more remained). Workspace-scoped,
  `judgments:read`. CSV text cells starting with `= + - @` are prefixed with
  `'` against formula injection; downloads carry `Content-Disposition`.
  Exports are limited to 2 per user / 8 per server (429), and a client that
  stops reading is cut off after 30 s idle.
- Report latency percentiles use a bounded log-linear histogram (±1%), so a
  long report cannot go quadratic; reports have a 60 s budget (503) and stop
  on client disconnect; the day hourly retention cuts through is no longer
  dropped (daily rollup minus surviving hours).
- CLI: `anubis report sla [--from --to --target --soul --format]` and
  `anubis export judgments --soul ID [--from --to --format --limit -o]`,
  using the `anubis login` session or `ANUBIS_API_TOKEN`.
- Dashboard: a Reports page ("Scrolls of Ma'at") with 7d/30d/90d/1y/custom
  periods (custom limited by retention), a per-soul SLA table, an SLO target
  with error budget, and CSV/NDJSON downloads. Soul uptime charts add 90-day
  and 1-year ranges (`/souls/:id/uptime?range=90d|1y`).

### Status page incidents and scheduled maintenance

- Dedicated, workspace-scoped endpoints (`settings:write`) to declare a status
  page incident (title, impact none/minor/major/critical, affected souls,
  status investigating/identified/monitoring/resolved), post timeline
  updates, resolve, edit and delete it, and to announce scheduled
  maintenance (start/end, affected souls, optional link to a one-off
  maintenance window whose schedule it follows). Writes are a locked
  read-modify-write of the page, so concurrent editors never lose an update;
  the whole-page PUT takes the same lock. `incidents` and `announcements`
  are read-only on page create/PUT (ignored; stored values kept), so that
  path can no longer bypass their validation. They replicate through the
  status-page save path.
- A page record is capped at 256 KiB serialized (well under the 1 MiB WAL
  entry limit after the Raft/WAL base64 wrapping; writes that would grow past
  it get 413), and every incident write drops resolved incidents and
  finished maintenance older than the 90-day public history.
- Each created incident, posted update and new announcement emails confirmed
  subscribers exactly once; metadata edits and deletes send nothing.
- The public page shows an active-incident banner coloured by impact,
  component status raised by incident impact (and "under maintenance" during
  announced work), upcoming/in-progress maintenance and a 90-day incident
  history with timelines. The JSON view adds `incident_history`,
  `maintenance` and `incident_impact`; the RSS feed lists page incidents and
  announcements. Text is plain text, escaped in HTML, JSON and RSS, with
  http(s) URLs linked (`rel="nofollow noopener noreferrer"`).
- Dashboard: an Incidents & maintenance panel per status page (list, create,
  post update, resolve, delete with confirmation, announcement editor, live
  preview link). Editing a page no longer re-sends its incidents.

### Heartbeat (push / cron) monitors

- New soul type `heartbeat`: the monitored job pings AnubisWatch instead of
  being probed, so a cron job, batch worker or backup that silently stops is
  detected. `weight` is the expected period (up to 31 days), `heartbeat.grace`
  how late a ping may be (1s-7d, default half the interval). No target.
- Public, token-authenticated `GET|POST /api/v1/heartbeat/{token}` (success),
  `/start` (measures run duration) and `/fail` (dead judgment; body or `?msg=`
  is the message, 1KB max, any content type). Plain-text `OK`; unknown tokens
  get 404; 30 pings per token per minute on top of the per-IP limit. Tokens
  are 256-bit, generated server-side, looked up by SHA-256 and compared in
  constant time, and redacted from request logs, traces and audit records.
- A ping records an `alive` judgment; a missed `weight + grace` deadline
  records `dead`, repeated every interval until a ping arrives, through the
  normal judgment path (storage, live updates, Ma'at alert rules and
  maintenance windows). The probe engine judges heartbeat souls with a
  checker that never dials.
- Cluster mode: any node accepts a ping and writes the soul's ping record
  (`{workspace}/heartbeats/{soul}`) through Raft; the owner, woken by the
  replicated write, is the only node that judges pings and deadlines.
- `GET /api/v1/souls/{id}/heartbeat` returns ping URLs (token only for
  editors and above) and the last ping; `POST .../heartbeat/rotate` replaces
  the token. Soul list/get responses return the token as `[REDACTED]`;
  updates keep it. Force check on a heartbeat soul answers 409.
- Type accepted by the config file (with an explicit `token`), REST, MCP
  `create_soul` (target now optional), gRPC (string type), `anubis watch
  --type heartbeat` and `anubis souls add|import` (token generated).
- Dashboard: Heartbeat type in the create/edit forms (interval + grace, no
  target); the soul page shows the ping URL with copy button, an example
  crontab line, token rotation and the last ping, result and run time.

### API keys for automation

- New `GET/POST /api/v1/api-keys` and `DELETE /api/v1/api-keys/{id}` issue,
  list and revoke workspace API keys (`anb_<id>_<secret>`). The plaintext is
  shown once; only its SHA-256 is stored (under `{workspace}/apikeys/`,
  replicated through Raft in cluster mode) and compared in constant time.
  Keys carry a role that may not rank above their creator's, an optional
  expiry of at most 366 days, a throttled `last_used_at`, and revocation.
- `Authorization: Bearer anb_...` authenticates REST, gRPC metadata,
  WebSocket, SSE and MCP; open streams close once the key is revoked. A key
  acts as `apikey:<id>`, so the audit log names it on every request. Keys
  cannot manage keys, change passwords or switch workspaces (403).
- RBAC: `admin` gains `apikeys:*` (owners have everything); `admin` and
  `editor` gain `judgments:read`, which gRPC judgment reads check and REST
  never required.
- CLI: `anubis apikey list|create|revoke`; `ANUBIS_API_TOKEN` accepts a key.
- Dashboard: Settings → API & Integrations has an API Keys panel (create with
  one-time reveal and copy, list, revoke with confirmation).

### Team members and invitations

- Local auth is multi-user. Accounts have an email (unique, case-insensitive),
  name, bcrypt password (same cost and policy), a role per workspace, a
  disabled flag and last sign-in. The configured admin becomes the owner of
  the default workspace and keeps its config/env password semantics,
  `anubis admin reset-password` and the persisted `admin_password_hash`.
  Brute-force lockout applies per account and client IP for every account.
- Existing `sessions.json` files migrate on load: identities, sessions and the
  admin record keep their shape (older binaries still read the admin), and
  the directory is added under new `accounts` / `invitations` keys.
- New endpoints (interactive sessions with `members:*` only; API keys get
  403): `GET|POST /api/v1/members`, `PATCH|DELETE /api/v1/members/{id}`,
  `DELETE /api/v1/users/{id}`, `GET|POST /api/v1/invitations`,
  `DELETE /api/v1/invitations/{id}`, and the public
  `POST /api/v1/auth/accept-invite`.
- Invitations: a single-use token, stored as SHA-256 and never logged,
  valid 7 days. With mail configured the `/accept-invite` link is emailed;
  otherwise the API returns it once for the admin to share. Admins can also
  create an account with an initial password, which must be changed at first
  sign-in (until then only `/auth/me` and `/auth/change-password` answer).
- Nobody can grant or manage a role above their own, and every workspace
  keeps an enabled owner. Disabling, deleting, removing or downgrading an
  account ends its sessions and live WebSocket/SSE streams at once, and its
  API keys stop authenticating while it lacks the key's role.
- OIDC and LDAP sign-ins are provisioned into the same persisted directory
  (first sign-in: viewer of the default workspace, as before); roles set in
  the members list are kept and applied on the next sign-in, and disabling
  takes effect on open sessions. An IdP account whose email belongs to a
  local account is refused rather than linked.
- HA: the directory is part of the shared authentication state, so every
  change commits through the same compare-and-swap as sessions. That state is
  one Raft entry capped at 192 KiB, so everything in it is capped so that all
  caps together still fit: 150 accounts, 25 pending invitations, 10 sessions
  per account and 200 in total (oldest evicted), 20 reset tokens (one per
  account, replaced), 64 replicated lockout sources.
- Security review fixes: account emails are ASCII-only and compared with
  ASCII case folding only (a Unicode look-alike such as `opſ@` could become
  the configured admin); reset links go to the account's stored address;
  without outgoing mail no reset token is issued at all (each grew the shared
  state for an unauthenticated caller); a refused member update changes
  nothing; invitations are void once the inviter loses the authority to issue
  them; existing accounts join another workspace only by accepting an
  invitation with their own password, and names are changed only by the user
  or someone with authority over all of its workspaces; `api` now ranks below
  `editor`, so an api member cannot mint editor keys; OIDC requires
  `email_verified: true` unless `auth.oidc.allow_unverified_email` is set;
  SSO first sign-ins count against `max_team_members`; gRPC
  `StreamJudgments`/`StreamVerdicts` re-check their credentials before each
  batch and every 30s and end with `Unauthenticated`/`PermissionDenied`;
  status page subscription limits key on the mailbox (case and `+tag`
  folded) and a page sends at most 100 confirmation emails an hour.
- `tenants.default_quotas.max_team_members` is enforced again (members plus
  pending invitations, at invite/create time) and reported by
  `GET /api/v1/quota` as `team_members`.
- Dashboard: Settings → Members (list, invite with copy-once link, create,
  role change, disable/enable, remove, pending invitations with revoke), an
  `/accept-invite` page, a forced password change screen, and the current
  user's name in Settings → Security.

### Outgoing mail: status page subscriptions and password reset

- New `mail:` section (host, port, username, password, from, tls
  `starttls|implicit|none`, timeout) and `server.public_url` for links; mail is
  off until `mail.host` is set, and then `server.public_url` is required.
  `mail.password` supports `${ENV}` expansion and is masked by
  `anubis config show`. Helm: `config.mail.*`, `config.server.publicURL`,
  `secrets.mailPassword` (key `mail-password`).
- New `internal/mail` package: SMTP transport, header-injection-safe
  multipart messages (Date, Message-ID, MIME) and an asynchronous retrying
  queue. The alert email channel now uses the same transport, so both dial
  through `probe.SafeDialContext`.
- Status page subscriptions work: double opt-in with a single-use, 48-hour,
  hashed confirmation token; confirm and unsubscribe links render a button
  (POST) so link scanners cannot act; RFC 8058 `List-Unsubscribe` one-click.
  Subscribe is rate limited per IP and per address and never reveals whether
  an address is subscribed. Confirmed subscribers are emailed when an alert
  incident for one of the page's souls opens, is acknowledged or resolves, and
  when an operator posts, updates or resolves a page incident; in a cluster
  only the leader sends. Without mail, `POST /status/subscribe` answers 503
  and pages hide the form (`subscriptions_available` in the page JSON). Only
  email subscriptions exist (webhook requests get 400). The slugs `subscribe`
  and `subscriptions` are reserved. Subscription writes replicate in cluster
  mode.
- Password reset: with mail configured, `POST /api/v1/auth/reset-password`
  emails a `<public_url>/reset-password?token=...` link (enumeration-safe,
  3 per address per hour), `/api/v1/auth/methods` reports `password_reset`,
  and the dashboard shows "Forgot password?" and a reset page. Without mail
  the response still points to `anubis admin reset-password`. Tokens are never
  logged.

### Workspace quotas are enforced

- With `tenants.enabled: true`, `tenants.default_quotas` now limits every
  workspace: `max_souls`, `max_journeys` and `max_alert_channels` refuse creates
  past the limit from REST, gRPC, MCP and config-file alert channels (one check
  in the shared storage adapters). Refusals name the quota and limit: HTTP 409
  `{"code":"quota_exceeded","quota":…,"limit":…}`, gRPC `RESOURCE_EXHAUSTED`,
  MCP error `-32002`. Updates are never refused for a count quota, so data over
  a lowered limit stays readable and editable.
- `check_interval_min` refuses a soul or journey created with, or changed to, a
  shorter interval; `retention_days` caps every time-series retention tier.
- Quotas are no longer defaulted to 100/20/10/…: 0 or unset means unlimited, and
  nothing is limited while tenants are disabled, so upgrading blocks nobody.
- `max_team_members` is enforced since member management exists (see Team
  members and invitations). The "tenants.* is not enforced yet" startup
  warning is gone.
- New `GET /api/v1/quota` reports the workspace's usage against its limits;
  Settings → Storage shows it, and the soul, journey and channel forms show a
  readable message when a create hits a quota.

### Storage and backup integrity

- Storage encryption keys shorter than 16 bytes are rejected (32+, e.g.
  `openssl rand -hex 32`, recommended); the key string is still used verbatim,
  so existing data stays readable. `ANUBIS_ALLOW_WEAK_ENCRYPTION_KEY=1` opens a
  store with a shorter key once for migration. An `encryption.keycheck` file in
  the data directory now makes startup fail on a wrong key, or on a missing key
  for an encrypted store, instead of mixing data under two keys.
- `/ready` reports not-ready after a WAL fsync failure (writes are refused until
  restart).
- WAL damage followed by valid entries now stops startup instead of being
  skipped (a skipped DELETE could resurrect a key). Set
  `ANUBIS_WAL_SKIP_CORRUPT=1` to skip it; a torn tail is still cut off silently.
- Backups carry an HMAC signature, so an edited archive is rejected. The
  generated backup key moves from `backups/.backup_key` to `<data dir>/backup.key`
  (migrated automatically) and is no longer copied beside each archive;
  `ANUBIS_BACKUP_ENCRYPTION_KEY` accepts 64-character hex. Older archives,
  `<archive>.key` sidecars and raw keys still restore; unsigned plain archives
  restore with an "unauthenticated" warning.

### Standalone binary and Docker completion

- Preserve distinct Judgment IDs at the same timestamp. New records use a
  timestamp/ID key suffix; legacy timestamp-only records remain readable and
  legacy same-ID rewrites stay in place. Replication deduplicates by ID. Older
  writers must not reopen new-format data directories; restore a pre-upgrade
  backup into empty storage to roll back.
- Private/protected status HTML, JSON, badges, widgets, feeds and password forms
  now use `private, no-store`. Private pages accept the normal login cookie,
  with legacy-cookie compatibility and canonical-cookie precedence. Password
  POST redirects remain on the same origin.
- Journey edit controls now follow viewer/editor/owner permissions correctly.
- CLI, Prometheus and tracing use the linked build version. Release image builds
  receive version, commit and a shared timestamp.
- Standalone Compose no longer needs a cluster secret for a disabled profile;
  the standalone service uses a read-only root and loopback port publishing.
  `ANUBIS_IMAGE` selects the release/candidate reference.
- The launcher preserves existing config and uses foreground `exec` instead of
  process-name-wide termination. Init credential files use owner-only access.
- Update the test-only undici dependency to 8.12.3 and retain the audit gate.
- Document supported standalone scope and cold-volume recovery in
  `docs/deployment/binary-and-docker.md`; optional HA/Kubernetes acceptance is
  separate from this release target.

### HA and production readiness

- **Journey persistence and ownership**: manual runs now return exhausted
  save/retry errors with the completed check result instead of reporting a
  successful save. A stopped or reassigned scheduled run whose saver finishes
  late no longer overwrites the replacement run's deduplication state. In
  cluster mode, manual runs wait for consensus and local application before
  acknowledging the record; scheduled runs retain asynchronous batching.
- **Alert ownership return**: a node reacquiring a Soul rebuilds its failure
  streak and status-duration clock from current replicated history, so an old
  ownership period cannot open an incident before the configured threshold.
  Notification cooldowns and channel rate limits are retained.
- **WAL format boundary (downgrade restriction)**: Judgment primary records,
  lookup indexes and live rollups now commit together in one checksummed
  `BATCH` frame and one fsync. Failed writes no longer acknowledge missing
  rollups or leave a primary record without its index. This binary reads
  legacy `PUT`/`DELETE` WAL records; older binaries do not understand `BATCH`
  and may silently discard those writes when recovering/checkpointing.
  Never open a newly written data directory with an older binary. Roll back
  using a pre-upgrade backup restored into a separate data directory.
- **HA shared authentication (opt-in, three-voter clusters)**: sessions, password
  changes, password-reset state, logout and lockouts now use a quorum-backed
  shared authority, so a user session is valid on every voter and revocation is
  cluster-wide. Failed or uncertain quorum commits never return successful
  credentials. Enabled by the chart when `statefulSet.replicas: 3` with
  verified peer mTLS and shared secrets; see
  `deploy/helm/anubiswatch/values-ha.example.yaml`.
- **Snapshot format boundary (downgrade restriction)**: large snapshots are now
  stored as immutable encrypted chunks with a small atomic manifest. New
  binaries read legacy snapshots, but **older binaries cannot read the new
  chunk-manifest format** — a Helm or binary rollback does not reverse the
  on-disk format. Before crossing this boundary, restore a pre-upgrade backup
  into a separate data directory; a Helm rollback alone is not a data rollback.
- **Credential rotation**: a global password change or logout is enforced on
  all voters (old passwords and revoked sessions are rejected everywhere
  immediately after the change commits). Local (non-cluster) installs keep
  single-node semantics.
- **Deployment settings required for HA**: explicit image reference (historical
  releases do not gain the shared-auth/Raft fixes from chart values alone),
  persistent storage per voter, autoscaling disabled, `Parallel` pod
  management, verified peer mTLS secret shared by all voters, and anti-affinity
  across workers. The chart rejects unsafe HA topologies and in-place
  standalone↔HA topology changes; config or managed-secret changes trigger a
  rollout. See `docs/deployment/production-runbook.md`.
- **CI**: the `load-tests` job now sets `ANUBIS_RUN_LOAD_TESTS=true` and asserts
  that the six `TestLoad_*` tests actually executed; previously the tests
  self-skipped and the job passed while running nothing.

### Documentation

- OpenAPI request bodies now match what the server reads. Souls take `http`
  (not `http_config`) and `weight`/`timeout` as duration strings, with no
  `interval`; rules take a `conditions` array (not `condition`) and require
  `channels`; journey steps put the method under `http.method`;
  `/auth/workspace` takes `workspace`. The 16 POST/PUT operations that had no
  documented body now have one, channel and soul types list every supported
  value, and the login response no longer claims to return a token (it is set
  as the `auth_token` cookie). A test now fails if a documented field is not a
  JSON field of the Go type the server decodes.

### Fixed

- Storage: the data directory is now locked (`<data>/LOCK`). Client commands
  that open storage directly (`judge` without a login, `backup`, `restore`,
  `souls import`, cluster commands) used to open it next to a running server;
  their startup rewrote `wal.log` and every later server write was lost on
  restart. They now refuse and say to use the API or stop the server.
- Storage: a WAL write that fails halfway (for example on a full disk) is
  cut off again, so it no longer hides every later write on restart. After a
  failed fsync the store refuses further writes until restarted.
- Storage: recovery skips a damaged entry in the middle of the WAL and
  continues with the next valid one, instead of discarding everything after
  it. The damaged original is kept as `wal.log.corrupt-<time>`. The data
  directory is fsynced after the WAL is replaced.
- CLI: commands that open storage directly now use the configured encryption
  key. On an encrypted store, `backup create` used to report no data and
  `restore` wrote plaintext the server could not read.
- Backup: backups (format 1.1) now contain every stored record — dashboards,
  maintenance windows, incidents, verdicts, status-page subscriptions — plus
  local user accounts and the admin password hash (not login sessions).
  `--include-history` also covers uptime summaries, journey runs and alert
  events, and restore now writes judgment history back. Format 1.0 backups
  still restore.
- Config: `storage.retention_days`, which `anubis init` writes, now sets raw
  judgment retention. It was ignored and every install kept 90 days.
- API: alert channels, alert rules, journeys and maintenance windows created
  without an `enabled` field are now enabled, as documented (souls already
  were). They used to be stored disabled and silently do nothing.
- API: updating an alert rule keeps its `created_at`; updating a workspace
  rejects a blank name and no longer lets the client set `deleted_at`.
- Acknowledging or resolving an incident that does not exist (or belongs to
  another workspace) returns 404 instead of 500, and is no longer logged as a
  server error.
- `anubis help` no longer shows internal tracking codes (K6/K7/K9) and names
  the config keys as they are written in the file (`necropolis.cluster_secret`,
  `auth.local.admin_password`) instead of the Go field names. The same codes
  are gone from the warnings the server logs.

## [0.2.1] - 2026-10-18

### Fixed

- Settings: the timezone list now offers every IANA zone the browser knows,
  plus "Viewer's local time" (the new default), and the chosen zone is applied
  to every date the dashboard shows. The binary embeds `time/tzdata`, so zone
  validation no longer depends on the host's zoneinfo.
- Cluster: a follower's peer list shows the real state of each node
  (follower/unreachable/unknown) instead of guessing.

### Removed

- The language setting and the "Digest Emails" entry. Neither was wired to
  anything; the dashboard is English only.

### Changed

- Container images are published to and documented for GHCR only
  (`ghcr.io/anubiswatch/anubiswatch`).
- Built with Go 1.27.2 (toolchain, CI and Dockerfile moved together);
  govulncheck v1.9.0 and golangci-lint v2.15.0 in CI.
- Dependency updates: Go minor/patch group, GitHub Actions, jsdom 30,
  @testing-library/jest-dom 7.

## [0.2.0] - 2026-10-17

This release makes AnubisWatch work end to end — single-node from `anubis init`
onward, the dashboard without data loss, and multi-node clustering — and turns
CI fully green on `main` for the first time (chaos, load and benchmark jobs
included). Details: PR #10.

### Upgrade notes

- Soul `weight`/`timeout` given as bare JSON numbers are nanoseconds; values
  below 1s / 1ms are now rejected. Use duration strings such as `"30s"`.
- Probes and alert channels refuse private/loopback targets unless
  `security.allow_private_targets` or `security.allowed_networks` allows them;
  a blocked soul now records a `dead` judgment explaining why.
- Cluster: the default distribution strategy is `hash`; with `cluster_secret`
  every Raft RPC is signed, so upgrade all nodes together and keep node clocks
  within 60s. `--join` sets `necropolis.raft.join` instead of deriving peer IDs.
- A password changed at runtime now survives restarts; changing the config
  password still takes effect. Recover a lost admin password with
  `anubis admin reset-password` (server stopped).

### Added

- `anubis login` / `logout` / `admin reset-password`; client commands read the
  server address and data directory from the config file.
- Multi-node: follower write forwarding, single-owner souls and journeys,
  replicated judgments/incidents/alert dedup and rate-limit state, signed Raft
  traffic, join by address, `anubis summon` / `banish`
  (`POST/DELETE /api/v1/cluster/nodes`).
- Dashboard: Telegram, OpsGenie, ntfy and SMS channels; IMAP souls; rule
  channel selection with auto-resolve; role-aware controls; SSO button;
  change-password form; degraded and maintenance states; working header search
  and incident bell.
- Live WebSocket events for incidents, alerts and soul changes;
  `GET /api/v1/auth/methods`.

### Fixed

- Dashboard edit screens no longer drop fields they do not show (souls, rules,
  status pages, journeys, channels); soul and journey lists load every page.
- MCP `tools/list`, `resources/list`, `prompts/list` returned empty bodies.
- Backups were empty on a fresh install; logging config was ignored;
  `anubis health` reported healthy with the server down; `config show` printed
  secrets; standalone API-created journeys never ran.
- Email alerts: missing From/Date headers, no implicit TLS, header injection.
- Settings saved to an in-memory map and were lost on restart.
- A data race in Raft log replication.

### Security

- Go 1.26.9 and updated `x/net`, `grpc` and OpenTelemetry dependencies
  (govulncheck and Trivy clean); `install.sh` verifies release checksums.

### Also in this release (accumulated since 0.1.4)

### Security

- The Trivy image gate ran with `ignore-unfixed: false`, so it also blocked on vulnerabilities with no published fix — `GO-2026-5932` (`x/crypto/openpgp`) and `CVE-2026-56852` (`x/text`), both transitive, both already at the newest published version of their module, and both reported by `govulncheck` as unreachable from this code ("affected by 0 vulnerabilities"). No change in this repository could have turned that job green. Now `ignore-unfixed: true`: the gate blocks on actionable findings (it is what caught the openssl CVE below), unfixed ones stay visible through the `always()` SARIF upload to the Security tab, and `govulncheck` remains a hard gate with real reachability analysis
- Base image now takes its pending security updates (`apk --no-cache upgrade`). `alpine:3.24` is pinned for reproducibility, but a pinned tag also freezes the package versions it shipped with: Trivy blocked the build on **CVE-2026-14456** (HIGH — OpenSSL QUIC unbounded memory growth) in `libcrypto3`/`libssl3` `3.5.7-r0`, fixed in `3.5.8-r0`. Image rescans clean; the Go binary itself had zero findings


- **`.dockerignore` excluded nothing on four pattern lines.** Docker does not strip a trailing `# comment` from a `.dockerignore` line, so `anubis.json         # local config with secrets` was parsed as a literal pattern matching no file. The root `anubis.json` — which carries a plaintext `auth.local.admin_password` — therefore reached the builder stage through `COPY . .`, along with `anubis`, `*.test`, and `.wrongstack/`. Comments moved onto their own lines; verified with a `COPY . /ctx` probe before and after
- `scripts/check-dockerignore.sh` had codified the same wrong assumption: its lint regex ended in `(#.*)?$`, explicitly accepting trailing comments, and it only inspected the **final** image — which in a multi-stage build can never observe a builder-stage leak. It now rejects inline comments and probes the build context directly
- Bumped `react-router-dom` 7.18.1 → 7.18.2 (GHSA-qwww-vcr4-c8h2, HIGH). The dashboard uses `BrowserRouter`, not the affected RSC mode, so it was not exploitable here

### Fixed

- `TestIntegration_JudgmentStorage` asserted through `ListJudgments(context.Background(), ...)`, which takes the workspace **only** from the context and so scanned `default` while the fixture wrote to `test-ws` — it read back 0 of 5 judgments. Rewritten to go through `ListJudgmentsNoCtx` (the path the REST API actually uses, which resolves the workspace from the soul) plus an explicitly scoped context, and extended to assert that a different workspace sees none of them. The production API was never affected; the test had simply never run in CI to say it was wrong
- The CI `build` job produced its Docker image without the version build args, so the image handed to `integration-tests` reported `dev`/`unknown`. Stamped like every other build path


- **`server.tls.min_version` was parsed but never read.** Both listeners hardcoded TLS 1.2, so an operator who set `min_version: 4` silently got TLS 1.2. `configs/anubis-prod.json`, the Helm chart's default `values.yaml`, and `values-production.example.yaml` all set it, and the chart templated it into the ConfigMap. It is now resolved through `TLSServerConfig.ResolveMinVersion()` and applied to the REST and gRPC listeners. Selectors `1` (TLS 1.0) and `2` (TLS 1.1) are rejected at config load rather than honoured, so the change can only raise the floor
- **Docker images reported `anubis version` = `dev`/`unknown`/`unknown`.** `Dockerfile` built with `-ldflags "-s -w"` and no `-X main.Version`, and `docker-build.yml` passed no `build-args` — so every published `ghcr.io/anubiswatch/anubiswatch:vX.Y.Z` was unidentifiable at runtime, while `SECURITY.md` asks vulnerability reporters for exactly that output. Added `VERSION`/`COMMIT`/`BUILD_DATE` build args, wired through `docker-build.yml` (both the scan candidate and the published image), and `make docker`
- **`anubis version --json` was documented but not implemented** — the flag was accepted and ignored, emitting the human-readable banner to anything trying to parse it
- Release binaries now stamp `main.Commit` and `main.BuildDate` as well as `main.Version`
- `RESTServer.Stop` closed `rateLimitStopCh` unconditionally, so a second call panicked with "close of closed channel". Guarded with `sync.Once`

### Changed

- **The API is described by one document again.** There were three, and they disagreed: a hand-maintained `docs/api/openapi.yaml` (18 paths) that was never served, a hardcoded `openapiJSON` blob in `rest.go` (42 paths, declaring an `info.version` of `4.0.0` that corresponded to nothing) that was, and a Go map merging a handful more paths in at request time. None covered the 93-route table. The spec now lives at `internal/api/openapi.yaml`, is embedded with `go:embed`, and is served as JSON at `/api/openapi.json`, as YAML at the new `/api/openapi.yaml`, and rendered by `/api/docs`. It documents every registered route — 17 had no entry in any of the three previous documents, including all of password reset, change-password, workspace switching, the OIDC endpoints, and every `/api/v1/alerts/{channels,rules}/{id}` operation
- `TestOpenAPISpecCoversEveryRoute` and `TestOpenAPISpecHasNoPhantomOperations` now fail the build if the router and the spec disagree in either direction, so the drift cannot silently return. Routes that are deliberately unpublished need an entry in `routesNotInSpec` with a reason
- `server.tls.prefer_server` removed from the shipped configs and Helm chart. It mapped onto `tls.Config.PreferServerCipherSuites`, which Go has ignored since 1.17. The Go field remains (deprecated, `omitempty`) so existing configs still load
- Standardised every frontend entry point on pnpm. `Makefile` (`dashboard-dev`), `web/package.json` (`build:embed`), and `scripts/test-e2e.sh` invoked bare `npm`, which has no `package-lock.json` to work from in this repo

### Removed

- Stale generated artifacts (~32 MB): `.tmp/anubis-e2e`, `.temp_files/`, root `coverage*.out`, `web/test-results/`, `web/.tmp-status/`, `web/.journeys-coverage/`, `web/vite.config.{js,d.ts}`
- `.github/RELEASE_v0.0.1.md` — superseded by this changelog and GitHub Releases

### Documentation

- `PRODUCTION_READINESS.md` (root) moved to `docs/`. The pre-existing `docs/PRODUCTION_READINESS.md` was a **different** document — the 2026-05-20 audit of v0.1.1, still listing three CRITICAL findings as open — and now lives at `docs/audits/2026-05-20-security-audit-v0.1.1.md` behind a "superseded" banner
- Fixed 8 broken relative links across `docs/CONFIGURATION.md`, `docs/INDEX.md`, and `docs/WEBSITE.md`; documented the `server.tls` block
- `CLAUDE.md`: corrected the CI job list (12 jobs; no separate `lint`/`security` job), the invalid `pnpm ci` command, stale dependency pins, and the route count; noted the two drifting OpenAPI documents
- `AGENTS.md`: the default port is 8443 in code — 8080 comes from `configs/anubis.yaml` and the container config, which the file stated as a flat fact


### Fixed (multi-node Raft was non-functional)

Re-enabling the six chaos tests in `internal/raft/chaos_test.go` — which carried unconditional `t.Skip("flaky …")` calls, making the CI `chaos-tests` job a green no-op — exposed that multi-node clustering had never actually worked. Five interlocking bugs, each masked by the skipped tests:

- **Inbound Raft RPCs were never wired to the node**: nothing called `TCPTransport.RegisterHandler`, and nothing produced into `Node.rpcCh`, so every incoming `AppendEntries`/`RequestVote`/`PreVote`/`InstallSnapshot`/`Heartbeat` was rejected with "unknown method". Followers could never hear from a leader or candidate. `Node.SetTransport` now registers a handler that feeds the node's RPC loop
- **`startElection` double-unlocked `n.mu`** on the election-win path (manual `Unlock` before `becomeLeader` plus a `defer Unlock`), crashing with `fatal error: sync: Unlock of unlocked RWMutex` the first time a real multi-node election was won. Lock discipline in the election path rewritten; vote RPCs no longer issued while holding the lock
- **`becomeLeader` called `sendHeartbeats` while holding `n.mu`**, which (after the data-race fix below) self-deadlocked the entire node — `LeaderID()`/`IsLeader()` callers then hung forever
- **Heartbeat requests were built off-lock** in per-peer goroutines, racing with `handleAppendEntriesResponse` writing `peer.matchIndex`/`nextIndex` (caught by `-race`). Requests are now built under `n.mu.RLock` before the send goroutines spawn
- **Leader anchored `AppendEntries` on `matchIndex` instead of `nextIndex-1`**: after any leader change (`nextIndex != matchIndex+1`) followers spliced entries at wrong log positions, truncated committed entries, and `processCommitted` span forever on the position/Index mismatch — pegging a core and making the node unresponsive. `PrevLogIndex` is now `nextIndex-1` per the Raft paper, and `processCommitted` advances by log position so a replication bug can no longer become an infinite spin
- **Pre-vote had no leader-stickiness check** (Raft §4.2.3): any follower whose election timer fired could depose a healthy leader, causing perpetual leadership churn — the original "flakiness" that motivated skipping the tests. `handlePreVote` now denies pre-votes while a live leader is known; `startElection` skips campaigning when leader contact is fresh

### Changed

- Chaos tests are gated behind `ANUBIS_RUN_CHAOS_TESTS=1` instead of unconditional skips; the CI job sets the variable, runs them under `-race`, and asserts at least 6 tests actually passed so the job can never silently regress to a no-op. Test assertions rewritten to wait for convergence (stable single leader, equal terms) instead of sampling instants; full suite passes 10/10 consecutive runs under `-race`

### Fixed (business-critical)

End-to-end test of the actual uptime-monitoring workflow (target up → down → up) exposed four interlocking bugs in the alert → incident pipeline. CI was green, audit was green, docs claimed it worked — but no incident had ever actually been created from a failure event. Each bug masked the next:

- **`consecutive_failures` condition was a no-op**: `internal/alert/manager.go` `checkConditions` had no case for the condition type referenced in every doc; rules using it silently never fired. Now tracks a per-(rule, soul) `failureStreak` counter that increments on each dead judgment and resets on any non-dead status (bounded at 1M to prevent overflow on permanently-down souls)
- **`scope.type=""` rejected all souls**: `ruleApplies` switched on `scope.Type` and returned false for the default case. The natural API client shape (`{"scope":{"soul_ids":[...]}}`) sets `soul_ids` without `Type`, so every such rule was silently skipped. Now infers type from which sub-field is populated; empty scope defaults to "all"
- **Incident records were never created**: alert events queued, channels dispatched notifications, but no code path persisted an `Incident`. `/api/v1/incidents` always returned empty regardless of rule firings. `recordIncident` now opens an Incident on first trigger and appends events on subsequent triggers for the same (rule, soul); `autoResolveOpenIncident` closes it on recovery when `rule.AutoResolve` is set
- **`/api/v1/incidents` hid resolved history**: `handleListIncidents` called `ListActiveIncidents()` which filtered out resolved entries — recovered incidents disappeared from the UI. Default now returns every incident; the previous behaviour is reachable via `?status=active`

### Tests

- `TestManager_ConsecutiveFailures_OpensAndAutoResolvesIncident` — full pipeline regression: 2 failures don't trigger, 3rd opens an incident, 4th appends to the same incident, recovery auto-resolves it, and a new failure streak opens a separate incident
- `TestManager_RuleApplies_InfersScopeFromSubfields` (5 sub-cases) — scope inference matrix
- Replaces the hollow `TestManager_ProcessJudgment` whose comment literally said "may or may not trigger depending on condition logic … just verify the method doesn't panic"

## [0.1.4] - 2026-05-22

### Security

- **CRITICAL-2 follow-up** (`internal/core/config.go`): `validate()` now rejects `tls.enabled: false` when `environment` is `"production"`. Operators who terminate TLS at a reverse proxy can use a different environment label (`"staging"`, `"behind-lb"`, etc.) or omit the field. Closes the remaining hardening item from the production-readiness audit
- **MEDIUM-11** (`internal/api/rest.go`): `/api/docs` now emits a scoped Content-Security-Policy that allows `cdn.jsdelivr.net` for Swagger UI scripts/styles/fonts and permits the required inline initialiser. The rest of the application keeps the strict `default-src 'self'` from `securityHeadersMiddleware`
- **MEDIUM-13** (`internal/auth/local.go`): brute-force lockout state is now persisted into the session file. After a restart, the lockout deadline still applies — an attacker can no longer bypass the 15-minute lockout by triggering a process restart. Stale entries (lockout expired AND last attempt outside the reset window) are dropped on load so the file doesn't grow unbounded

### Cleanup ("fazla ise kes at")

- Removed stale dashboard source at `internal/dashboard/` (16 files: old JSX, `package.json`, `pnpm-lock.yaml`, `vite.config.js`, etc.). The canonical dashboard moved to `web/` long ago; only `embed.go`/`embed_test.go`/`dist/` were still in use here. CI `gofmt` filter also dropped the now-pointless `internal/dashboard/node_modules` exclusion
- Removed empty `data/` and orphan root `anubis` binary (both gitignored, no longer needed locally)

### Tests

- `TestLocalAuthenticator_LockoutPersistence` — confirms a triggered lockout survives `NewLocalAuthenticator` restart over the same session file
- `TestLocalAuthenticator_LockoutPersistence_ExpiredDropped` — confirms fully-expired entries are dropped on load
- `TestLocalAuthenticator_LockoutPersistence_ClearedOnSuccess` — confirms successful login clears the failure record from disk
- `TestValidate_ProductionRequiresTLS` (8 sub-cases) — confirms environment + TLS interplay (production with/without TLS, casing, whitespace, non-production environments unaffected)
- `TestHandleOpenAPIDocs` extended to assert the scoped CSP override contains the required directives for Swagger UI's CDN assets

## [0.1.3] - 2026-05-21

### CI / Build

- **Frontend toolchain**: all GitHub Actions jobs (test-frontend, e2e-dashboard, build, release) switched from `npm ci` to `pnpm install --frozen-lockfile`. The frontend dependency upgrade had regenerated `pnpm-lock.yaml` but left `package-lock.json` stale by 16+ packages, so every job that used `npm ci` was failing
- **Dockerfile**: `npm ci` replaced with `pnpm install --frozen-lockfile` (pnpm installed via `npm install -g pnpm@10` since Alpine's nodejs does not bundle corepack)
- **Helm tests**: removed lint/template/guardrail references to `deployments/charts/anubiswatch/` — that chart was deleted in commit e7b82e2 ("clean: remove duplicate dirs...") but the CI workflow still referenced it
- **Orphan lockfile**: `web/package-lock.json` deleted (project uses pnpm)

### Fixed

- **gofmt drift**: eleven files (mostly tests + `core/config.go`, `core/feather.go`, `api/rest.go`, `journey/executor.go`, `telemetry/tracer.go`, `grpcapi/server.go`) had drifted struct field alignment. Go 1.26.3 (CI) is stricter than 1.26.0 (local), so the drift only surfaced in CI's Lint job; `gofmt -w` applied across the tree
- **ESLint**: `eslint-plugin-react-hooks` v7's new strict rules (`set-state-in-effect`, `immutability`, `purity`, `use-memo`) flagged canonical React patterns (fetch-on-mount, derived `Date.now()`, callbacks referencing each other via refs/timers) as errors; these are disabled with rationale documented in `web/eslint.config.js`
- **ErrorBoundary test**: dropped three unused imports/variables (`Component`, `ReactNode`, `err`) that tripped `@typescript-eslint/no-unused-vars`
- **Playwright e2e**: smoke spec headings re-synced with the Egyptian-themed dashboard rename (Souls → Essence, Judgments → Weighings, Alerts → Divine Warnings, Incidents → Cries of Chaos, Maintenance → Sacred Rest, Journeys → Voyages, Cluster → Necropolis, Status Pages → Temple Squares, Settings → Pharaoh's Chamber); the suite went from 1 failure cascading into 7 skipped tests back to 8/8 passing
- **Playwright e2e (CI flakiness)**: `submitSoulEditProtocolPayload` now waits for the `/api/v1/souls/{id}` GET response before asserting on the "Edit Soul" heading, so the 30s deadline doesn't include cold-cache asset load + auth round-trip on slow CI hosts

## [0.1.2] - 2026-05-21

### Security

- **CRITICAL**: SSRF protection — removed `grpc`, `tcp`, `udp` schemes from allowed URL schemes; only `http`, `https`, `ws`, `wss` are now permitted
- **CRITICAL**: LDAP authentication — local fallback now gated on `isConnectionFailure()`; anonymous LDAP bind can no longer silently fall back to local admin account
- **CRITICAL**: Password reset — token prefix removed from structured log output
- **HIGH**: LDAP filter injection — `ldap.EscapeFilter()` now applied in default filter case (empty `UserFilter`)
- **HIGH**: OIDC issuer validation — issuer claim normalized on both provider response and config sides (trailing-slash mismatch fixed)
- **MEDIUM**: REST TLS — explicit `tls.Config{MinVersion: TLS 1.2, PreferServerCipherSuites: true}` on `ListenAndServeTLS`
- **MEDIUM**: HSTS header — `Strict-Transport-Security` now sent only when TLS is enabled
- **MEDIUM**: X-Forwarded-For spoofing — added `TrustedProxies` config; `realIP()` function respects known proxy IPs; XFF is ignored without trusted proxy configured
- **MEDIUM**: Status page deletion — slug and domain index deletion errors now logged instead of silently ignored
- **MEDIUM**: TimeSeries compaction — `stopMu sync.Mutex` added to protect `stopCh` channel from race conditions
- **Configuration**: `api_keys.enabled` set to `false` in container config (no validation implementation)

### Added

- `server.trusted_proxies` config field for X-Forwarded-For validation
- `server.tls.min_version` and `server.tls.prefer_server` fields for TLS cipher control
- `TestSSRFValidator_ValidateTarget_BlockedSchemes` covering disallowed schemes
- `TestIsConnectionFailure` with 12 test cases for LDAP connection vs auth error discrimination

### Helm

- `values.yaml`: added `tls.cert`, `tls.key`, `tls.min_version`, `tls.prefer_server`, `trustedProxies` fields
- `values-production.example.yaml`: documented TLS and `trustedProxies` production configuration
- `templates/configmap.yaml`: wired new TLS and `trustedProxies` fields into `anubis.yaml` configmap

## [0.1.1] - 2026-04-12

### Added
- Comprehensive configuration validation for all config types
- Soul configuration validation with protocol-specific checks
- Channel configuration validation (webhook, slack, telegram, email, etc.)
- Alert rule validation with condition type checking
- Server, storage, auth, and logging config validation

### Changed
- Refactored `cmd/anubis/main.go` into smaller command-group files (`backup.go`, `cluster.go`, `judge.go`, `soul.go`, `system.go`, `util.go`)
- Moved server-specific adapters and helpers from `main.go` into `server.go`
- Enhanced `validate()` to automatically call `setDefaults()` before validation

### Fixed
- Auth config `setDefaults` no longer overrides an explicit `enabled: false` in config files (`AuthConfig.Enabled` changed to `*bool`)

## [0.1.0] - 2026-04-06

### Added
- MCP server integration at `/api/v1/mcp` endpoint for AI agent integration
- 8 built-in MCP tools: list_souls, get_soul, force_check, get_judgments, list_incidents, get_stats, acknowledge_incident, create_soul
- 3 MCP resources: getting-started, api-reference, status/current
- 3 MCP prompts: analyze-soul, incident-summary, create-monitor-guide
- Duat Journey executor for multi-step synthetic monitoring
- Variable extraction from HTTP responses (JSON path, regex, headers, cookies)
- Status page generator with HTML/JSON serving
- Status page custom domain support
- Status page password protection (protected visibility)
- Status page custom themes
- Status page RSS feed support
- Status page SVG badge generation for embedding
- Workspace-based multi-tenancy with namespace isolation
- RBAC with 5 roles: Owner, Admin, Editor, Viewer, API
- Quota management per workspace
- API pagination for all list endpoints
- API rate limiting (100 requests/minute per IP)
- Request validation middleware
- Alert deduplication with configurable cooldown
- Alert escalation policies with multi-stage escalation
- Alert acknowledgment workflow
- Circuit breaker pattern for probe engine (per-soul failure tracking)
- Concurrency limiting for probe checks (default: 100 concurrent)
- Region-based probe filtering
- Health check endpoint at `/health`
- Workspace context middleware for multi-tenant operations

### Changed
- Updated Go version to 1.26
- Updated CI/CD pipelines with security scanning (gosec)
- Improved Raft test coverage from 71.7% to 86.0%
- Dashboard build made optional in Dockerfile

### Documentation
- API.md with complete REST API reference
- TROUBLESHOOTING.md with deployment troubleshooting guide
- docs/adr/ with 8 Architecture Decision Records
- Updated CONTRIBUTING.md with current project structure

### Fixed
- REST server test compatibility with MCP server integration
- Status page uptime calculation
- Soul status tracking
- WebSocket console errors (disabled in favor of REST polling)
- MDNS mutex protection for conn field
- Various lint issues across packages
- Release workflow artifact handling

## [0.0.1] - 2026-04-04

### Added
- Initial release of AnubisWatch
- 10 protocol checkers: HTTP/HTTPS, TCP, UDP, DNS, ICMP, SMTP, IMAP, gRPC, WebSocket, TLS
- Embedded B+Tree storage (CobaltDB) with WAL and MVCC
- Raft consensus for distributed clustering
- Probe engine with adaptive intervals
- Alert engine with compound conditions and rate limiting
- REST API, WebSocket, and gRPC interfaces
- React 19 + Tailwind 4.1 dashboard
- Single binary deployment with zero dependencies
- Multi-tenancy support with workspaces and role-based access control
- Public status pages with custom domains, password protection, and uptime history
- 9 alert notification channels (Slack, Discord, Telegram, Email, PagerDuty, OpsGenie, SMS, Ntfy, Webhook)
- MCP (Model Context Protocol) server for AI integration
- Time-series storage with automatic downsampling
- Dashboard embedding in single binary (React 19 + Tailwind 4.1)
- Status page REST API endpoints
- Kubernetes Helm chart for deployment
- Docker and docker-compose support (single-node and 3-node cluster)
- Installation script for easy Linux/macOS setup
- systemd service file for production deployments
- Homebrew formula for macOS/Linux
- GHCR-exclusive container images (multi-arch: amd64, arm64, arm/v7)

### Documentation
- README.md with features, quick start, and comparison table
- BRANDING.md with complete brand guidelines
- CONFIGURATION.md with full configuration reference
- DEPLOYMENT.md with deployment guides
- GHCR.md with container registry documentation
- openapi.yaml with OpenAPI 3.1.0 specification
- WEBSITE.md with anubis.watch landing page content
- CONTRIBUTING.md with contribution guidelines
- INDEX.md with documentation index
- RELEASE_TEMPLATE.md for GitHub Releases
- MARKETING.md with launch materials

---

[0.1.1]: https://github.com/AnubisWatch/anubiswatch/releases/tag/v0.1.1
[0.1.0]: https://github.com/AnubisWatch/anubiswatch/releases/tag/v0.1.0
[0.0.1]: https://github.com/AnubisWatch/anubiswatch/releases/tag/v0.0.1
