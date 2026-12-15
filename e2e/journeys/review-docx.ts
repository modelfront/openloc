/**
 * Word review file helpers for journeys: read and rewrite a DOCX part with
 * python3's zipfile (on every CI machine; Node has no zip writer built in),
 * and edit one row of an OpenLoc review table as a reviewer's Word would.
 */
import { expect } from "@playwright/test";
import { execFileSync } from "child_process";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";

/** Runs a python3 zipfile script on a DOCX held in memory, in a temp dir. */
function withDocx<T>(docx: Buffer, fn: (dir: string, file: string) => T): T {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "review-docx-"));
  try {
    const file = path.join(dir, "review.docx");
    fs.writeFileSync(file, docx);
    return fn(dir, file);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

export function readDocxPart(docx: Buffer, part: string): string {
  return withDocx(docx, (_, file) => execFileSync("python3", [
    "-c", "import sys,zipfile;sys.stdout.buffer.write(zipfile.ZipFile(sys.argv[1]).read(sys.argv[2]))",
    file, part,
  ]).toString("utf8"));
}

/** The DOCX with one part replaced; every other entry is copied as is. */
export function replaceDocxPart(docx: Buffer, part: string, body: string): Buffer {
  return withDocx(docx, (dir, file) => {
    const bodyFile = path.join(dir, "part.xml");
    const out = path.join(dir, "edited.docx");
    fs.writeFileSync(bodyFile, body, "utf8");
    execFileSync("python3", ["-c", [
      "import sys,zipfile",
      "src,dst,part,body=sys.argv[1:5]",
      "with zipfile.ZipFile(src) as zi, zipfile.ZipFile(dst,'w',zipfile.ZIP_DEFLATED) as zo:",
      "  for i in zi.infolist(): zo.writestr(i, open(body,'rb').read() if i.filename==part else zi.read(i.filename))",
    ].join("\n"), file, out, part, bodyFile]);
    return fs.readFileSync(out);
  });
}

/**
 * Edits one row of the review table the way a reviewer in Word does: the
 * Target cell's paragraph becomes `targetPara`, the empty Comment cell's
 * becomes `commentPara`. The row is found by its segment key, which sits in
 * the locked `#` content control.
 */
export function editReviewRow(doc: string, key: string, targetPara: string, commentPara: string): string {
  const rows = doc.split("<w:tr>");
  const i = rows.findIndex(r => r.includes(`w:val="openloc-seg:${key}"`));
  expect(i, `review file has a row for segment ${key}`).toBeGreaterThan(0);
  // cells[0] is the row properties; then #, Source, Target, Comment, Match, Status.
  const cells = rows[i].split("<w:tc>");
  expect(cells.length, "a review row has six cells").toBe(7);
  cells[3] = cells[3].replace(/<w:p>[\s\S]*<\/w:p>/, targetPara);
  cells[4] = cells[4].replace("<w:p/>", commentPara);
  rows[i] = cells.join("<w:tc>");
  return rows.join("<w:tr>");
}
