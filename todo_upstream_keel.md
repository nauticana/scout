# Upstream gaps: keel

## Recording a named-SQL write in the change log

**Gap.** A service that writes by named SQL records its own change: check that the table logs changes, refuse a logged table when the repository composes no `TableLogger`, default the actor and request id from the context, and call `LogChange` before the write commits. keel's user service and each library above it carry their own copy of that step.

**Proposed neutral API.** One repository-level recorder for service writes, for example `RecordChange(ctx, change)`, that performs the step for any composed `TableLogger`.

**Blocked downstream work.** `internal/changelog.Recorder` holds the copy.
