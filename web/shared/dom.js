// Small DOM helpers.

export function el(tag, attrs = {}, ...kids) {
  const node = document.createElement(tag);
  for (const [name, value] of Object.entries(attrs)) {
    if (name === 'style') throw new Error('style attributes are not allowed');
    if (value === false || value === null || value === undefined) continue;
    if (name === 'class') node.className = value;
    else if (/^on[A-Z]/.test(name)) node.addEventListener(name.slice(2).toLowerCase(), value);
    else node.setAttribute(name, value === true ? '' : value);
  }
  for (const kid of kids.flat(Infinity)) {
    if (kid !== null && kid !== undefined && kid !== false) node.append(kid);
  }
  return node;
}

export function clear(node) {
  node.replaceChildren();
  return node;
}

export function newId(prefix) {
  const bytes = crypto.getRandomValues(new Uint8Array(8));
  return `${prefix}_${Array.from(bytes, (v) => v.toString(16).padStart(2, '0')).join('')}`;
}

export function clamp(n, lo, hi) {
  return Math.min(Math.max(n, lo), hi);
}
