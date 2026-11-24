/* «PDF-ке түсіру»: the book with the student's marks drawn into a copy, made in the browser with pdf-lib (MIT;
   nothing is uploaded). Highlights become translucent rectangles, ink strokes lines, sticky notes a coloured square
   plus a standard PDF text annotation (its UTF-16 text needs no embedded font, so Kazakh and Russian notes keep
   every letter). Coordinates go from the reader's page-relative ones (top-left origin, the page as displayed) to PDF
   user space through the page's crop box and /Rotate. */
import type { NRect } from './geometry';
import type { HighlightData, InkData, Mark, MarkColor, NoteData } from './types';

export interface PdfBox { x: number; y: number; width: number; height: number }

/** a page-relative point (u right, v down, as displayed) → PDF user space, for /Rotate 0, 90, 180, 270 */
export function toPdfPoint(u: number, v: number, box: PdfBox, rot: number): [number, number] {
  const { x, y, width: W, height: H } = box;
  switch (((rot % 360) + 360) % 360) {
    case 90: return [x + v * W, y + u * H];
    case 180: return [x + W - u * W, y + v * H];
    case 270: return [x + W - v * W, y + H - u * H];
    default: return [x + u * W, y + H - v * H];
  }
}

/** a page-relative rectangle → an axis-aligned PDF rectangle (x, y = bottom-left) */
export function toPdfRect(r: NRect, box: PdfBox, rot: number): PdfBox {
  const a = toPdfPoint(r[0], r[1], box, rot), b = toPdfPoint(r[0] + r[2], r[1] + r[3], box, rot);
  return { x: Math.min(a[0], b[0]), y: Math.min(a[1], b[1]), width: Math.abs(b[0] - a[0]), height: Math.abs(b[1] - a[1]) };
}

/** the displayed width of the page in PDF units (stroke widths are relative to it) */
export const displayedWidth = (box: PdfBox, rot: number) => (((rot % 180) + 180) % 180 === 90 ? box.height : box.width);

export const RGB: Record<MarkColor, [number, number, number]> = {
  yellow: [1, 0.85, 0.2], green: [0.45, 0.85, 0.45], blue: [0.45, 0.7, 1], pink: [1, 0.55, 0.75],
  red: [0.85, 0.15, 0.2], black: [0.1, 0.1, 0.12], violet: [0.36, 0.27, 0.79],
};

/** Draws the marks into the PDF bytes and returns the new file. `place` gives rectangles for highlights that were
    made in text mode and never shown on the page. */
export async function burnIn(bytes: ArrayBuffer, marks: Mark[], place: (m: Mark) => Promise<NRect[]>): Promise<Uint8Array> {
  const { PDFDocument, PDFHexString, LineCapStyle, rgb } = await import('pdf-lib');
  const doc = await PDFDocument.load(bytes, { ignoreEncryption: true, updateMetadata: false });
  const pages = doc.getPages();
  for (const m of marks) {
    if (m.deleted) continue;
    const page = pages[m.page - 1];
    if (!page) continue;
    const cb = page.getCropBox();
    const box = { x: cb.x, y: cb.y, width: cb.width, height: cb.height };
    const rot = page.getRotation().angle;
    const col = RGB[m.color ?? (m.kind === 'ink' ? 'black' : 'yellow')];
    const color = rgb(col[0], col[1], col[2]);
    if (m.kind === 'highlight') {
      const d = m.data as HighlightData;
      const rects = d.rects.length ? d.rects : await place(m);
      for (const r of rects) page.drawRectangle({ ...toPdfRect(r, box, rot), color, opacity: 0.35, borderWidth: 0 });
      if (d.note && rects[0]) addNote(rects[0][0] + rects[0][2], rects[0][1], d.note);
    } else if (m.kind === 'ink') {
      const d = m.data as InkData;
      const base = d.width * displayedWidth(box, rot);
      const opacity = d.tool === 'marker' ? 0.4 : 1;
      if (d.points.length === 1) {
        const [x, y] = toPdfPoint(d.points[0][0], d.points[0][1], box, rot);
        page.drawCircle({ x, y, size: base / 2, color, opacity });
      }
      for (let i = 1; i < d.points.length; i++) {
        const p = d.points[i - 1], q = d.points[i];
        const [x1, y1] = toPdfPoint(p[0], p[1], box, rot), [x2, y2] = toPdfPoint(q[0], q[1], box, rot);
        const thickness = d.tool === 'marker' ? base : base * (0.5 + (p[2] + q[2]) / 2);
        page.drawLine({ start: { x: x1, y: y1 }, end: { x: x2, y: y2 }, thickness, color, opacity, lineCap: LineCapStyle.Round });
      }
    } else if (m.kind === 'note') {
      const d = m.data as NoteData;
      addNote(d.x, d.y, d.text);
    }

    function addNote(u: number, v: number, text: string) {
      const [x, y] = toPdfPoint(Math.min(u, 0.97), Math.max(v, 0.02), box, rot);
      const s = 14;
      page.drawRectangle({ x, y: y - s, width: s, height: s, color: rgb(1, 0.85, 0.2), borderColor: rgb(0.35, 0.3, 0.1), borderWidth: 1 });
      const annot = doc.context.obj({
        Type: 'Annot', Subtype: 'Text', Rect: [x, y - s, x + s, y], Contents: PDFHexString.fromText(text), Name: 'Comment',
        C: [1, 0.85, 0.2], F: 4, Open: false, T: PDFHexString.fromText('SIVA'),
      });
      page.node.addAnnot(doc.context.register(annot));
    }
  }
  return doc.save({ useObjectStreams: true });
}

/** the exported file's name: the book's name with «(SIVA белгілері)» */
export const exportName = (name: string) => `${name.replace(/[\\/:*?"<>|]+/g, ' ').trim().slice(0, 120) || 'book'} (SIVA).pdf`;
