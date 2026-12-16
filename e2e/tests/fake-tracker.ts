import http from "http";

// A fake issue tracker for the E2E specs, at the frontend port + 14
// (TRACKER_URL in the Makefile, the test stacks and CI). It answers the
// instance API with the instance key the fake store hands out, files reports,
// mints passes and serves an embedded page that talks to the app as the real
// one does (tracker:ready, tracker:route, tracker:report). A pass for the
// support team's view goes only to the emails in `team`.

/** A report the fake received: its text fields and its file names. */
export interface Report {
  id: number;
  fields: Record<string, string>;
  files: string[];
  actor: { org: { id: number; name: string }; user: { id: number; email: string; role: string } };
}

export interface FakeTracker {
  server: http.Server;
  reports: Report[];
  /** The emails a pass for the support team's view is given to; anyone else is refused it. */
  team: string[];
}

/** The text fields and file names of a multipart body. */
function parseForm(body: Buffer, contentType: string): { fields: Record<string, string>; files: string[] } {
  const boundary = /boundary=(.+)$/.exec(contentType)?.[1] ?? "";
  const fields: Record<string, string> = {};
  const files: string[] = [];
  for (const part of body.toString("latin1").split(`--${boundary}`)) {
    const name = /name="([^"]*)"/.exec(part)?.[1];
    if (!name) continue;
    const filename = /filename="([^"]*)"/.exec(part)?.[1];
    if (filename !== undefined) files.push(filename);
    else fields[name] = part.slice(part.indexOf("\r\n\r\n") + 4).replace(/\r\n$/, "");
  }
  return { fields, files };
}

const decodeActor = (raw: string | undefined) =>
  raw ? JSON.parse(Buffer.from(raw, "base64url").toString("utf8")) : undefined;

export function fakeTracker(instanceKey: string, port: number): FakeTracker {
  const t: FakeTracker = { server: http.createServer(), reports: [], team: [] };
  let origin = "";
  t.server.on("request", (req, res) => {
    const url = new URL(req.url ?? "/", "http://tracker.invalid");
    const chunks: Buffer[] = [];
    req.on("data", c => chunks.push(c));
    req.on("end", () => {
      const body = Buffer.concat(chunks);
      const json = (status: number, v: unknown) => {
        res.writeHead(status, { "Content-Type": "application/json" });
        res.end(JSON.stringify(v));
      };
      if (url.pathname.startsWith("/embed/")) {
        // The page the app frames: says it is ready, and moves or asks for the
        // report form when a button is clicked, as the tracker's page does.
        res.writeHead(200, { "Content-Type": "text/html", "Content-Security-Policy": `frame-ancestors ${origin}` });
        res.end(`<!doctype html><body><h1 data-testid="fake-tracker-page">Tracker</h1>
<p data-testid="fake-tracker-hash"></p>
<p data-testid="fake-tracker-view">${url.searchParams.get("view") === "team" ? "team" : "member"}</p>
<button data-testid="fake-tracker-open">Open issue 7</button>
<button data-testid="fake-tracker-report">Report an issue</button>
<script>
const o = ${JSON.stringify(origin)};
document.querySelector('[data-testid=fake-tracker-hash]').textContent = location.hash.replace(/pass=[^&]*/, 'pass=…');
parent.postMessage({ type: 'tracker:ready' }, o);
document.querySelector('[data-testid=fake-tracker-open]').onclick = () => parent.postMessage({ type: 'tracker:route', path: '/issues/7' }, o);
document.querySelector('[data-testid=fake-tracker-report]').onclick = () => parent.postMessage({ type: 'tracker:report' }, o);
</script></body>`);
        return;
      }
      if (req.headers.authorization !== `Bearer ${instanceKey}`) {
        json(401, { error: { code: "key_invalid", message: "The instance key is not valid." } });
        return;
      }
      const path = url.pathname.replace(/^\/instance\/v1/, "");
      if (req.method === "POST" && path === "/issues") {
        const { fields, files } = parseForm(body, req.headers["content-type"] ?? "");
        // A question or feedback has no severity and no priority.
        if (["question", "feedback"].includes(fields.kind) && (fields.severity || fields.reported_priority)) {
          json(400, { error: { code: "Bad Request", message: "A question or feedback has no severity and no priority." } });
          return;
        }
        if (!fields.title) {
          json(400, { error: { code: "Bad Request", message: "The title has 1 to 200 characters." } });
          return;
        }
        const report = { id: t.reports.length + 1, fields, files, actor: decodeActor(req.headers["x-openloc-actor"] as string) };
        t.reports.push(report);
        json(201, { data: { id: report.id, title: fields.title, status: "open" } });
      } else if (req.method === "POST" && path === "/embed-passes") {
        const r = JSON.parse(body.toString("utf8"));
        if (r.team && !t.team.includes(decodeActor(req.headers["x-openloc-actor"] as string)?.user.email)) {
          json(403, { error: { code: "team_refused", message: "The team's view is not available to this user on this server." } });
          return;
        }
        origin = r.origin;
        const where = r.issue_id ? `/issues/${r.issue_id}` : "/issues";
        json(201, { data: { pass: "e2e-pass", expires_at: new Date(Date.now() + 120_000).toISOString(),
          url: `http://localhost:${port}/embed/?i=e2e${r.team ? "&view=team" : ""}&theme=${r.theme}#${where}?pass=e2e-pass` } });
      } else if (req.method === "GET" && path.startsWith("/issues/")) {
        // The assistant's outcome check: the caller reported it.
        const r = t.reports.find(x => `/issues/${x.id}` === path);
        if (r) json(200, { data: { issue: { id: r.id, title: r.fields.title, status: "open", can_edit: true }, comments: [] } });
        else json(404, { error: { code: "Not Found", message: "issue not found" } });
      } else if (req.method === "GET" && path === "/events") {
        json(200, { data: [], next: Number(url.searchParams.get("after") ?? 0), has_more: false });
      } else if (path.startsWith("/orgs/")) {
        res.writeHead(204);
        res.end();
      } else {
        json(404, { error: { code: "Not Found", message: "not found" } });
      }
    });
  });
  return t;
}
