import { fromHtml } from "hast-util-from-html";
import { sanitize, type Schema } from "hast-util-sanitize";
import { toHtml } from "hast-util-to-html";
import { find, svg } from "property-information";

/**
 * The HTML an `html` fence may use to draw a visual: layout and text
 * elements, tables, a <style> block, and static SVG. Everything interactive or
 * able to load or run something (scripts, frames, forms, embeds, links to
 * stylesheets, SVG <use>/<foreignObject>/animation, event handlers) is removed.
 * The result still renders inside a sandboxed, script-less frame.
 */
const HTML_TAGS = [
  "div", "span", "p", "br", "hr", "b", "strong", "i", "em", "u", "s", "small", "sub", "sup", "mark",
  "code", "pre", "kbd", "abbr", "time", "ul", "ol", "li", "dl", "dt", "dd",
  "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "figure", "figcaption",
  "section", "header", "footer", "article", "aside", "nav", "details", "summary",
  "table", "caption", "colgroup", "col", "thead", "tbody", "tfoot", "tr", "th", "td",
  "a", "img", "meter", "progress", "style"
];

const SVG_TAGS = [
  "svg", "g", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon", "text", "tspan",
  "defs", "linearGradient", "radialGradient", "stop", "marker", "clipPath", "mask", "pattern", "title", "desc"
];

/** Written as they appear in markup; converted to hast property names below. */
const SVG_ATTRIBUTES = [
  "viewBox", "xmlns", "preserveAspectRatio", "d", "x", "y", "x1", "y1", "x2", "y2", "dx", "dy",
  "cx", "cy", "r", "rx", "ry", "fx", "fy", "points", "pathLength", "fill", "fill-opacity", "fill-rule",
  "clip-rule", "stroke", "stroke-width", "stroke-opacity", "stroke-dasharray", "stroke-dashoffset",
  "stroke-linecap", "stroke-linejoin", "stroke-miterlimit", "opacity", "transform", "text-anchor",
  "dominant-baseline", "alignment-baseline", "font-size", "font-weight", "font-family", "font-style",
  "letter-spacing", "offset", "stop-color", "stop-opacity", "gradientUnits", "gradientTransform",
  "spreadMethod", "marker-start", "marker-mid", "marker-end", "markerWidth", "markerHeight", "markerUnits",
  "refX", "refY", "orient", "clip-path", "clipPathUnits", "mask", "maskUnits", "patternUnits",
  "patternTransform", "vector-effect", "shape-rendering", "visibility"
].map((attribute) => find(svg, attribute).property);

const visualSchema: Schema = {
  tagNames: [...HTML_TAGS, ...SVG_TAGS],
  attributes: {
    "*": ["className", "id", "style", "title", "role", "ariaLabel", "ariaHidden", "ariaDescribedBy", "ariaLabelledBy", "dir", "lang", "width", "height", ...SVG_ATTRIBUTES],
    a: ["href"],
    img: ["src", "alt", "loading"],
    td: ["colSpan", "rowSpan", "align"],
    th: ["colSpan", "rowSpan", "align", "scope"],
    col: ["span"],
    colgroup: ["span"],
    ol: ["start", "reversed"],
    details: ["open"],
    meter: ["value", "min", "max", "low", "high", "optimum"],
    progress: ["value", "max"],
    time: ["dateTime"]
  },
  protocols: {
    href: ["http", "https", "mailto"],
    src: ["http", "https", "data"]
  },
  // The frame is isolated from the page, so ids can stay as written for SVG url(#id) references.
  clobber: [],
  strip: ["script", "noscript", "template", "iframe", "frame", "object", "embed", "form", "button", "input", "select", "textarea", "option", "link", "meta", "base", "foreignObject", "use", "animate", "animateMotion", "animateTransform", "set", "audio", "video", "source", "track", "canvas"]
};

export function sanitizeVisualHtml(html: string): string {
  const tree = fromHtml(html, { fragment: true });
  return toHtml(sanitize(tree, visualSchema));
}
