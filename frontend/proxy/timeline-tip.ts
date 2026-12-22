import { el, type Child } from './dom';

const contents = new WeakMap<Element, () => Child[]>();

/** Describes a mark in a chart to pointer users; its data must also be in text. */
export function describe(target: Element, content: () => Child[]): void {
  target.setAttribute('data-tip', '');
  contents.set(target, content);
}

/** A pointer-transparent card for the marks that `describe` registered in `root`. */
export function tipLayer(root: HTMLElement): HTMLElement {
  const tip = el('div');
  tip.className = 'timeline-tip';
  tip.setAttribute('aria-hidden', 'true');
  tip.hidden = true;
  function hide() {
    tip.hidden = true;
  }
  root.addEventListener('pointerover', (event) => {
    const target = event.target instanceof Element ? event.target.closest('[data-tip]') : undefined;
    const content = target && contents.get(target);
    if (!target || !content) return hide();
    tip.replaceChildren(...content());
    tip.hidden = false;
    const bounds = root.getBoundingClientRect();
    const mark = target.getBoundingClientRect();
    const centre = mark.left + mark.width / 2 - bounds.left - tip.offsetWidth / 2;
    const left = Math.max(0, Math.min(centre, bounds.width - tip.offsetWidth));
    const above = mark.top - tip.offsetHeight - 8;
    const top = above < 0 ? mark.bottom + 8 : above;
    tip.style.transform = `translate(${Math.round(left)}px, ${Math.round(top - bounds.top)}px)`;
  });
  root.addEventListener('pointerleave', hide);
  root.addEventListener('click', hide);
  return tip;
}
