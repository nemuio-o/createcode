(() => {
  const GROUPS = {
    conversation: [
      '.conversation-heading', '.messages > .message.assistant', '.messages > .run-state',
      '.messages > .activity-stream', '.messages > .message-edit',
      '.composer-area > .plan-steps-card', '.composer-area > .todo-card',
      '.composer-area > .decision-dock', '.composer-area > .composer', '.composer-area > .composer-meta',
    ],
    workPane: ['.workspace-tabs', '.workspace-caption', '.workspace-empty'],
    settings: ['.settings-toolbar', '.settings-main-description', '.settings-content > section'],
  };
  const firstTextLeft = (el) => {
    const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT, {
      acceptNode: (n) => (n.textContent.trim() ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP),
    });
    const node = walker.nextNode();
    if (!node) return null;
    const range = document.createRange();
    range.selectNodeContents(node);
    return Math.round(range.getBoundingClientRect().left);
  };
  const out = {};
  for (const [group, selectors] of Object.entries(GROUPS)) {
    const rows = [];
    for (const sel of selectors) {
      const el = document.querySelector(sel);
      if (!el) continue;
      const r = el.getBoundingClientRect();
      if (r.width === 0 || r.height === 0) continue;
      const text = firstTextLeft(el);
      rows.push({ sel, left: Math.round(r.left), right: Math.round(r.right), textInset: text === null ? null : text - Math.round(r.left) });
    }
    if (rows.length) {
      const lefts = new Set(rows.map((x) => x.left));
      out[group] = { aligned: lefts.size === 1, rows };
    }
  }
  out.horizontalOverflow = document.documentElement.scrollWidth > window.innerWidth;
  return out;
})();

