/* Passage HTML and inline math of exam content. Passages come from admin-imported bundles (body_html,
   template_html): they are cleaned to a small tag allow-list in the browser before they are shown.
   Math ($…$ in stems and options) is shown as text with ^/_ as superscript/subscript until a KaTeX renderer lands
   (architecture: lib/sim/math.tsx, a later slice). */

const TAGS = new Set(['P', 'BR', 'B', 'STRONG', 'I', 'EM', 'U', 'SUP', 'SUB', 'SPAN', 'UL', 'OL', 'LI', 'H3', 'H4', 'BLOCKQUOTE',
  'TABLE', 'THEAD', 'TBODY', 'TR', 'TH', 'TD', 'SMALL']);
const ATTRS = new Set(['data-p', 'colspan', 'rowspan']);

/** keep only harmless markup: allow-listed tags (others are unwrapped, script/style dropped) and a few attributes */
export function cleanHtml(html: string): string {
  if (typeof document === 'undefined') return '';
  const t = document.createElement('template');
  t.innerHTML = html;
  const walk = (n: Node) => {
    for (const c of [...n.childNodes]) {
      if (c.nodeType === Node.ELEMENT_NODE) {
        const el = c as Element;
        const tag = el.tagName.toUpperCase();
        if (['SCRIPT', 'STYLE', 'IFRAME', 'OBJECT', 'EMBED', 'TEMPLATE', 'SVG', 'MATH', 'NOSCRIPT'].includes(tag)) { el.remove(); continue; }
        walk(el);
        if (!TAGS.has(tag)) { el.replaceWith(...el.childNodes); continue; }
        for (const a of [...el.attributes]) if (!ATTRS.has(a.name)) el.removeAttribute(a.name);
      } else if (c.nodeType !== Node.TEXT_NODE) c.remove();
    }
  };
  walk(t.content);
  return t.innerHTML;
}

export type MathPart = { text: string; math: boolean };
/** split «Solve $x^2 = 4$ for x» into text and math parts; «\$» stays a dollar sign */
export function mathParts(s: string): MathPart[] {
  const out: MathPart[] = [];
  const re = /(?<!\\)\$([^$]+?)(?<!\\)\$/g;
  let last = 0;
  for (const m of s.matchAll(re)) {
    if (m.index! > last) out.push({ text: s.slice(last, m.index), math: false });
    out.push({ text: m[1], math: true });
    last = m.index! + m[0].length;
  }
  if (last < s.length) out.push({ text: s.slice(last), math: false });
  return out.map(p => (p.math ? p : { ...p, text: p.text.replace(/\\\$/g, '$') }));
}

export type ScriptPart = { text: string; pos: 'base' | 'sup' | 'sub' };
/** «x^2+y_{10}» → x, ²(sup "2"), +y, sub "10"; a few TeX words become their signs */
export function scripts(math: string): ScriptPart[] {
  const tex: Record<string, string> = { '\\cdot': '·', '\\times': '×', '\\div': '÷', '\\le': '≤', '\\leq': '≤', '\\ge': '≥', '\\geq': '≥',
    '\\ne': '≠', '\\neq': '≠', '\\pi': 'π', '\\sqrt': '√', '\\pm': '±', '\\theta': 'θ', '\\circ': '°', '\\infty': '∞' };
  let s = math.replace(/\\[a-zA-Z]+/g, w => tex[w] ?? w.slice(1));
  s = s.replace(/frac\{([^}]*)\}\{([^}]*)\}/g, '($1)/($2)');
  const out: ScriptPart[] = [];
  const re = /([\^_])(?:\{([^}]*)\}|(.))/g;
  let last = 0;
  for (const m of s.matchAll(re)) {
    if (m.index! > last) out.push({ text: s.slice(last, m.index), pos: 'base' });
    out.push({ text: m[2] ?? m[3], pos: m[1] === '^' ? 'sup' : 'sub' });
    last = m.index! + m[0].length;
  }
  if (last < s.length) out.push({ text: s.slice(last), pos: 'base' });
  return out.map(p => ({ ...p, text: p.text.replace(/[{}]/g, '') }));
}
