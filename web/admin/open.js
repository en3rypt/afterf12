// From one page to a thing on another. One wish is remembered until the page
// that it is for takes it.

let wish = null;

// what is a small object: { key }, { off }, { profile }, { macro }, { item },
// { agent } or { phone }.
export function askFor(page, what) {
  wish = { page, what };
}

export function openAt(page, what) {
  askFor(page, what);
  location.hash = page;
}

export function takeAsked(page) {
  if (wish?.page !== page) return null;
  const { what } = wish;
  wish = null;
  return what;
}
