export interface NotificationPrefs {
  enabled: boolean;
  includeReview: boolean;
}

const PREFS_KEY = 'agent-board:notifications';

export function loadNotificationPrefs(): NotificationPrefs {
  try {
    const raw = window.localStorage.getItem(PREFS_KEY);
    if (!raw) return { enabled: false, includeReview: false };
    const parsed = JSON.parse(raw) as Partial<NotificationPrefs>;
    return {
      enabled: Boolean(parsed.enabled),
      includeReview: Boolean(parsed.includeReview),
    };
  } catch {
    return { enabled: false, includeReview: false };
  }
}

export function saveNotificationPrefs(prefs: NotificationPrefs): void {
  try {
    window.localStorage.setItem(PREFS_KEY, JSON.stringify(prefs));
  } catch {
    // Ignore storage failures
  }
}

export function formatBoardTitle(needsInputCount: number, needsReviewCount: number): string {
  const total = needsInputCount + needsReviewCount;
  return total > 0 ? `(${total}) Agent Board` : 'Agent Board';
}

export function buildFaviconHref(hasNeedsInput: boolean): string {
  const dot = hasNeedsInput
    ? `<circle cx="24" cy="8" r="7" fill="#f59e0b" stroke="#000000" stroke-width="2"/>`
    : '';
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="6" fill="#000000" stroke="#262626" stroke-width="1.5"/><rect x="5" y="7" width="6" height="18" rx="1" fill="#3291ff"/><rect x="13" y="7" width="6" height="12" rx="1" fill="#50e3c2"/><rect x="21" y="7" width="6" height="15" rx="1" fill="#ededed"/>${dot}</svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}

export function applyFavicon(hasNeedsInput: boolean): void {
  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
  if (!link) {
    link = document.createElement('link');
    link.rel = 'icon';
    document.head.appendChild(link);
  }
  link.href = buildFaviconHref(hasNeedsInput);
}
