---
title: "Errors and limits"
summary: "What an error response looks like, the codes to handle, and the rate limit."
order: 20
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-23
sources:
  - internal/httputil/errors.go
  - internal/httputil/response.go
  - internal/httputil/ratelimit.go
  - internal/auth/ratelimit.go
  - internal/auth/pat_gate.go
  - internal/auth/middleware.go
  - internal/auth/vendororg.go
  - internal/api/api.go
  - internal/planlimit/planlimit.go
  - internal/publicapi/*.go
  - internal/projectarchive/archive.go
  - internal/storeterms/handler.go
  - internal/hold/errors.go
  - internal/segmentedit/errors.go
  - internal/filterprofile/*.go
  - internal/translationmemory/import_spool.go
related: [getting-started/authentication]
---
## Error shape

Every error has the same body:

```json
{
  "error": {
    "code": "read_only_key",
    "message": "This access key is read-only."
  }
}
```

`code` is for your code to check. `message` is for people and may change. Some errors also carry `field`, the request field that was wrong.

## Status codes

| Status | Meaning |
|---|---|
| `400` | The request is wrong, or an upload is too large. `message` says what to fix. |
| `401` | The key is missing, expired or revoked. |
| `403` | Your role may not call this endpoint, or the key is **Read only** (`read_only_key`). A key of a vendor organization gets `vendor_org_restricted` ("Vendor organizations can’t use this.") on every `/api/v1` endpoint, and `client_inactive` ("The organization this vendor works for is not active.") while the client organization it works for is not approved. It gets `vendor_org_disabled` ("The organization you work for has turned off access for your organization.") instead of `vendor_org_restricted` once that client has turned the vendor organization off. In any organization, `membership_disabled` ("Your access to this organization is disabled. Ask its admin to enable it.") means the organization disabled the key owner's membership. On a server we host and share, an organization whose trial or managed hosting ended is read-only: every write except a project download, a QA report export and deleting the organization gets `org_read_only` ("This organization has no trial or managed hosting, so it is read-only. You can still export or delete your data. Write to support@openloc.com to buy managed hosting and support."), whatever the key's role. Reads keep working. A new file that does not fit in the storage of the plan (the organization's own, or the whole server's) gets `plan_limit_reached`, on a file upload and on a portal request none of whose files fits; a portal request with a file that fits is taken, and names the others in `not_sent`. A test organization whose words of the month are used up also gets `plan_limit_reached` on a new file, until the month turns (UTC). Everything else keeps working. None of these pass on retry; `plan_limit_reached` clears only when the plan gets more storage, projects are deleted or, for the words of a test organization, the month turns. `store_terms_required` ("An owner or admin of this organization must accept the OpenLoc Integration Store Terms before anyone can use OpenLoc.") comes on every `/api/v1` call, for any key of an organization whose Store Terms nobody has accepted, until an owner or admin accepts them once in the app; calls work from then on. On a server OpenLoc hosts and shares, an organization that has not ticked its terms gets the same code with "An owner or admin of this organization must accept the terms before anyone can use OpenLoc." |
| `404` | The item does not exist in your organization. |
| `409` | The item changed since you read it, or its state does not allow the action. Read it again, then retry. With `segment_held`, someone has the segment open in the editor; `message` names them. Try again later, not at once. With `project_archived` ("This project is archived and read-only. Unarchive it to make changes."), the project is archived: every write to it, its files, jobs, segments or comments is refused, while reads, downloads and deleting the project still work. Unarchive the project first. Archiving a draft, or a project with automation still running, also answers `409`. |
| `422` | Quality checks block a segment confirm (`QAErrorsBlocked`). `qa_issues` lists each failed check with its `check_type`, `severity` and `message`. Fix the translation, then confirm again. |
| `429` | Too many requests (`rate_limited`). |
| `500` | Something failed on our side. A create that answers 500 has saved nothing, so you can send it again. |
| `502` | `POST /api/v1/invites` saved the invite, but its email was not sent (`invite_email_failed`). The invite is pending, so sending the same request again answers `409`. Once the server's email works, resend the invite in the app (**Pending invites**), or revoke it with `DELETE /api/v1/invites/{inviteID}` (the id is in `GET /api/v1/invites`) and create it again. |
| `503` | The server is busy; the request itself is fine. Either the key could not be checked right now (`unavailable`, "The service is busy. Try again in a moment."; the key is still valid, do not discard it), or an upload, export or sentence join of an XML or HTML file, or a TM import of an Excel or XLIFF file, found too many large files in work (`parser_busy`, "Too many large files are being read right now. Try again in a moment."), or a TM import upload of any format found no room next to other uploads and imports, your organization's own included, or your organization already has too many unfinished imports (`imports_busy`, "The server is busy with other imports. Try again later."; nothing was started). Retry shortly; after `imports_busy`, send the file again later. A server with no email set up answers `POST /api/v1/invites` with `email_unavailable` ("This server can't send email yet, so nobody can be invited. Whoever runs the server sets up email: see Send email in the self-hosting guide."); nothing is saved, and retrying does not help until email is set up. |

## Split and join errors

`POST /api/v1/jobs/{jobID}/segments/{translationID}/split` and `POST /api/v1/jobs/{jobID}/segments/join` refuse with these codes.

| Status | `code` | When |
|---|---|---|
| `400` | `split_position` | `offset` is not a valid cut: it is inside a tag pair or `{…}`, or not between two words. |
| `400` | `split_unsupported` | The segment cannot be split, for example a PO plural form. |
| `400` | `split_tags` | The segment's tags cannot be split, for example XLIFF inline codes with escaped markup. |
| `400` | `join_count` | Fewer than two segments. |
| `400` | `join_not_adjacent` | The segments do not follow each other. |
| `400` | `join_other_unit` | The segments are not sentences of one paragraph or pieces of one split segment ("Only sentences of one paragraph, or the pieces of one split segment, can be joined."). In Word and PDF files, paragraphs join too when both have the same style and nothing sits between them; a pair that may not join answers "These paragraphs cannot be joined: their styles differ, or a table, picture or break sits between them." |
| `400` | `join_partial` | The join leaves out a piece of a split sentence. Include every piece. |
| `400` | `join_unsafe` | The sentences cannot be joined in this file format. |
| `409` | `segment_locked` | A segment is locked. |
| `409` | `segment_in_flight` | A segment is being pre-translated. |
| `409` | `pipeline_running` | Pre-translation is running on the job. |
| `409` | `conflict` | `expected_updated_at` no longer matches. Read the segment again. |
| `409` | `segment_held` | Someone has a segment open in the editor. |

Retry the `409` codes when the cause has passed.

## Filter profile errors

The filter profile endpoints and a `filter_profile_id` on an upload refuse with these statuses. They carry no specific `code`; check the status and read `message`, which calls a filter profile a file configuration, its name in the app. [Filter profiles](/api-docs/guides/filter-profiles) has the calls.

| Status | When |
|---|---|
| `400` | `filter_profile_id` on an upload is not a profile of the file's format, or the format has no filter profiles. |
| `400` | `options` has a column that is not a column letter, a sheet name outside 1 to 31 characters, an element or attribute name that is not a valid name, an attribute that is not a text attribute or any attribute of `meta`, `link`, `base`, `html` or `head` (see [Filter profiles](/api-docs/guides/filter-profiles)), an XML `attributes` element or attribute name with a prefix (`message` gives the name without it) or an XML attribute that is never text, such as `href`, `id` or `onclick`, an XML do-not-translate marker without a value, an XML `limit` whose `kind` is not `attribute` or `tag` ("A character limit is stored in an attribute or in a tag."), that has a name but no kind ("Choose whether the character limit "…" is an attribute or a tag.") or a kind but no name ("Name the attribute that holds the character limit."; `tag` for a tag), or a list longer than its cap. |
| `400` | `tag_patterns` has more than 20 patterns ("A file configuration can have at most 20 tag patterns."), a pattern over 200 characters ("Tag pattern N is too long: at most 200 characters."), a name over 100 characters ("The name of tag pattern N is too long: at most 100 characters."), a pattern that is not a valid regular expression ("Tag pattern N is not a valid regular expression: …") or one that matches empty text ("Tag pattern N matches empty text."). N counts from 1. |
| `400` | `json.exclude_keys` has more than 20 patterns ("A file configuration can have at most 20 key patterns."), a pattern over 200 characters ("Key pattern N is too long: at most 200 characters."), a pattern that is not a valid regular expression ("Key pattern N is not a valid regular expression: …") or one that matches every key ("Key pattern N matches every key."). N counts from 1. |
| `400` | `regex` (a regex text profile) has no rule ("Add at least one rule with a source group."), more than 20 rules ("A file configuration can have at most 20 rules."), a rule over 1000 characters ("Rule N is too long: at most 1000 characters."), a name over 100 characters ("The name of rule N is too long: at most 100 characters.") or a rule that is not valid; the message names it ("Rule N …"). N counts from 1. |
| `400` | A regex text profile is created or replaced with no extra file ending ("Add at least one file ending: a regex text file configuration reads only files with its endings."). A file reaches such a profile only through its endings. |
| `400` | A project create names `filter_profile_ids` ("A project takes its file configuration per format from its template or the organization's defaults. Choose another configuration for a file when you upload it (filter_profile_id)."). `error.field` is `filter_profile_ids`. |
| `400` | A template names a profile for the regex text format (`"regex" has no file configurations.`), or one is set as the organization default ("Regex text configurations cannot be an organization default: a file reaches one only through its file endings."). Those profiles are read only through their endings. |
| `400` | A file is read as regex text but no regex text profile is chosen for it ("Pick a regex text file configuration for this file."). |
| `409` | The profile is built-in: it cannot be replaced or deleted. |
| `409` | `updated_at` on a replace no longer matches the profile. Read it again and resend. |
| `409` | A profile with this name already exists for the format. |
| `409` | Templates still use the profile you delete. Choose another profile for them first. |
| `409` | The profile you delete is the organization's default for its format. Set another default first. |

## Rate limits

Each key has its own limit: 10 requests per second, with short bursts of up to 40. Over the limit, the API returns `429` with a `Retry-After` header that gives the seconds to wait.
