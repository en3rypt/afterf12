// Which form the window gives the deck. The CSS asks the attributes, so that the editor can set them for a preview.

const L = '(orientation: landscape) and ', P = '(orientation: portrait) and ';
const IS = {
  large: `${L}(min-width: 880px) and (min-height: 640px), ${P}(min-width: 740px) and (min-height: 900px)`,
  upright: '(orientation: portrait)',
  low: `${L}(max-width: 760px), ${L}(max-height: 351px), ${P}(max-height: 735px), ${P}(max-width: 333px)`,
  tiny: `${P}(max-width: 291px), ${L}(max-width: 635px)`,
  short: `${L}(min-width: 880px) and (min-height: 640px) and (max-height: 739.98px)`,
  slim: `${L}(max-width: 539.98px)`,
  flat: `${L}(max-height: 289.98px), ${P}(max-height: 479.98px)`,
};

// Writes the form on every .dk, and again with each change of the window; then changed runs. Returns what dresses a .dk that is new.
export function watchForm(changed) {
  const lists = Object.entries(IS).map(([name, query]) => [name, matchMedia(query)]);
  const dressForm = (node) => {
    const is = Object.fromEntries(lists.map(([name, list]) => [name, list.matches]));
    node.dataset.form = (is.large ? ['wide', 'tall'] : ['side', 'up'])[Number(is.upright)];
    for (const name of ['low', 'tiny', 'short', 'slim', 'flat']) node.toggleAttribute(`data-${name}`, is[name]);
  };
  const set = () => {
    for (const node of document.querySelectorAll('.dk')) dressForm(node);
    changed?.();
  };
  for (const [, list] of lists) list.addEventListener('change', set);
  set();
  return dressForm;
}
