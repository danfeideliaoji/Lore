import { storageKey } from './storage-key.mjs';
// Display-only workbench behavior. Story mutations stay in the existing clients.
const displayKey = storageKey('display.v1');

export function readDisplayPreferences(storage) {
  const preferences = { theme: 'dark', size: 'medium', font: 'sans', sidebar: true, console: true };
  try {
    const saved = JSON.parse(storage?.getItem(displayKey));
    for (const [key, allowed] of Object.entries({ theme: ['dark', 'light'], size: ['small', 'medium', 'large'], font: ['sans', 'serif'] })) {
      if (allowed.includes(saved?.[key])) preferences[key] = saved[key];
    }
    for (const key of ['sidebar', 'console']) if (typeof saved?.[key] === 'boolean') preferences[key] = saved[key];
  } catch { /* Display preferences are optional. */ }
  return preferences;
}

export function bindTabs(list) {
  const buttons = [...list.querySelectorAll('[role="tab"]')];
  const select = (name, focus = false) => {
    const selected = buttons.find(button => button.id.endsWith(`-${name}`));
    if (!selected) return;
    for (const button of buttons) {
      const active = button === selected;
      button.setAttribute('aria-selected', String(active)); button.tabIndex = active ? 0 : -1;
      list.ownerDocument.getElementById(button.getAttribute('aria-controls')).hidden = !active;
    }
    const panel = list.ownerDocument.getElementById(selected.getAttribute('aria-controls'));
    if (panel.parentElement) panel.parentElement.scrollTop = 0;
    if (focus) selected.focus();
  };
  for (const button of buttons) {
    const name = button.id.slice(button.id.indexOf('-') + 1);
    button.addEventListener('click', () => select(name));
    button.addEventListener('keydown', event => {
      const vertical = list.getAttribute('aria-orientation') === 'vertical';
      const next = vertical ? 'ArrowDown' : 'ArrowRight', previous = vertical ? 'ArrowUp' : 'ArrowLeft';
      let index = buttons.indexOf(button);
      if (event.key === next) index = (index + 1) % buttons.length;
      else if (event.key === previous) index = (index - 1 + buttons.length) % buttons.length;
      else if (event.key === 'Home') index = 0;
      else if (event.key === 'End') index = buttons.length - 1;
      else return;
      event.preventDefault(); select(buttons[index].id.split('-').slice(1).join('-'), true);
    });
  }
  const selected = buttons.find(button => button.getAttribute('aria-selected') === 'true') || buttons[0];
  select(selected.id.split('-').slice(1).join('-'));
  return { select };
}

export function attachWorkbench(doc = document, view = window) {
  const id = name => doc.getElementById(name);
  let storage; try { storage = view.localStorage; } catch { /* Optional preferences. */ }
  const preferences = readDisplayPreferences(storage);
  const save = () => { try { storage?.setItem(displayKey, JSON.stringify(preferences)); } catch { /* Keep this session usable. */ } };
  const mobile = view.matchMedia('(max-width: 960px)'), narrow = view.matchMedia('(max-width: 600px)');
  const root = id('workbench'), sidebar = id('workbenchSidebar'), consolePane = id('storyConsole');
  const projectTabs = bindTabs(id('projectTabs'));
  bindTabs(id('consoleTabs'));
  let drawer = '', drawerOpener = null, focusMode = false;

  function applyReading() {
    doc.documentElement.dataset.theme = preferences.theme;
    doc.documentElement.style.setProperty('--reading-size', { small: '15px', medium: '17px', large: '20px' }[preferences.size]);
    doc.documentElement.style.setProperty('--reading-font', preferences.font === 'serif' ? '"STSong", "Songti SC", "SimSun", serif' : 'var(--nova-font)');
    for (const kind of ['size', 'font', 'theme']) {
      for (const button of doc.querySelectorAll(`[data-reading-${kind}]`)) button.setAttribute('aria-pressed', String(button.dataset[`reading${kind[0].toUpperCase()}${kind.slice(1)}`] === preferences[kind]));
    }
  }
  for (const kind of ['size', 'font', 'theme']) for (const button of doc.querySelectorAll(`[data-reading-${kind}]`)) {
    button.addEventListener('click', () => {
      preferences[kind] = button.dataset[`reading${kind[0].toUpperCase()}${kind.slice(1)}`]; applyReading(); save();
    });
  }
  applyReading();

  function applyShell() {
    const leftOpen = !focusMode && (mobile.matches ? drawer === 'sidebar' : preferences.sidebar);
    const rightOpen = !focusMode && (mobile.matches ? drawer === 'console' : preferences.console);
    root.classList.toggle('sidebar-collapsed', !leftOpen);
    root.classList.toggle('sidebar-open', mobile.matches && leftOpen);
    root.classList.toggle('focus-mode', focusMode);
    consolePane.classList.toggle('collapsed', !rightOpen);
    for (const [pane, visible, name] of [[sidebar, leftOpen, 'sidebar'], [consolePane, rightOpen, 'console']]) {
      pane.inert = !visible; pane.setAttribute('aria-hidden', String(!visible));
      if (mobile.matches && drawer === name) { pane.setAttribute('role', 'dialog'); pane.setAttribute('aria-modal', 'true'); }
      else { pane.removeAttribute('role'); pane.removeAttribute('aria-modal'); }
    }
    id('toggleSidebarBtn').setAttribute('aria-expanded', String(leftOpen));
    id('toggleSidebarBtn').setAttribute('aria-label', leftOpen ? '收起作品导航' : '展开作品导航');
    id('toggleConsoleBtn').setAttribute('aria-expanded', String(rightOpen));
    id('focusModeBtn').setAttribute('aria-pressed', String(focusMode));
    id('focusModeBtn').setAttribute('aria-label', focusMode ? '退出专注阅读' : '专注阅读');
    id('drawerBackdrop').hidden = !mobile.matches || !drawer;
    id('workspaceMain').querySelector('.story-stage-pane').inert = mobile.matches && Boolean(drawer);
    id('workspaceMain').querySelector('.denova-topbar').inert = mobile.matches && Boolean(drawer);
    id('projectTabs').setAttribute('aria-orientation', narrow.matches ? 'horizontal' : 'vertical');
  }
  function closeDrawer(restore = true) {
    const opener = drawerOpener; drawer = ''; drawerOpener = null; applyShell();
    if (restore) opener?.focus();
  }
  function togglePane(name, opener) {
    const wasFocused = focusMode;
    focusMode = false;
    if (mobile.matches) {
      if (drawer === name) return closeDrawer();
      drawer = name; drawerOpener = opener; applyShell();
      (name === 'sidebar' ? id('closeSidebarBtn') : id('closeConsoleBtn')).focus();
    } else {
      preferences[name] = wasFocused || !preferences[name]; save(); applyShell();
      if (!preferences[name]) opener.focus();
    }
  }
  id('toggleSidebarBtn').onclick = () => togglePane('sidebar', id('toggleSidebarBtn'));
  id('toggleConsoleBtn').onclick = () => togglePane('console', id('toggleConsoleBtn'));
  id('closeSidebarBtn').onclick = () => closeDrawer();
  id('closeConsoleBtn').onclick = () => {
    if (mobile.matches) closeDrawer();
    else { preferences.console = false; save(); applyShell(); id('toggleConsoleBtn').focus(); }
  };
  id('drawerBackdrop').onclick = () => closeDrawer();
  id('focusModeBtn').onclick = () => { focusMode = !focusMode; drawer = ''; applyShell(); };
  const closeOnNavigation = event => {
    if (mobile.matches && event.target.closest('button') && !event.target.closest('#closeSidebarBtn, #closeConsoleBtn')) closeDrawer();
  };
  sidebar.addEventListener('click', closeOnNavigation, true);
  // Only editor links close the console drawer; its tabs remain usable.
  for (const name of ['mobileCardBtn', 'mobileWorldbookBtn', 'consoleWorldbookBtn']) id(name).addEventListener('click', () => { if (mobile.matches) closeDrawer(); }, true);
  id('storyNavBtn').onclick = () => { if (mobile.matches) closeDrawer(); id('composerInput').focus(); };
  id('projectBtn').addEventListener('click', () => projectTabs.select('library'));
  id('projectName').addEventListener('click', () => projectTabs.select('details'));
  for (const button of doc.querySelectorAll('[data-project-page]')) button.addEventListener('click', () => {
    if (id('projectBtn').disabled) return;
    id('projectBtn').click(); projectTabs.select(button.dataset.projectPage);
  });
  const resize = () => {
    const activeDrawer = drawer, opener = drawerOpener;
    drawer = ''; drawerOpener = null; applyShell();
    if (activeDrawer && (activeDrawer === 'sidebar' ? sidebar : consolePane).inert) opener?.focus();
  };
  mobile.addEventListener('change', resize); narrow.addEventListener('change', applyShell);
  doc.addEventListener('click', event => {
    if (!id('readingMenu').contains(event.target)) id('readingMenu').open = false;
  });
  doc.addEventListener('keydown', event => {
    if (doc.querySelector('dialog[open]')) return;
    if (event.key === 'Escape' && drawer) { event.preventDefault(); closeDrawer(); return; }
    if (event.key === 'Escape' && id('readingMenu').open) { id('readingMenu').open = false; id('readingMenu').querySelector('summary').focus(); return; }
    if (event.key === 'Escape' && focusMode) { focusMode = false; applyShell(); id('focusModeBtn').focus(); return; }
    if (event.key !== 'Tab' || !drawer) return;
    const pane = drawer === 'sidebar' ? sidebar : consolePane;
    const buttons = [...pane.querySelectorAll('button:not([disabled]), a[href], summary, [tabindex="0"]')].filter(node => node.tabIndex >= 0 && node.getClientRects().length && !node.closest('[hidden]'));
    const first = buttons[0], last = buttons.at(-1);
    if (event.shiftKey && doc.activeElement === first) { event.preventDefault(); last?.focus(); }
    else if (!event.shiftKey && doc.activeElement === last) { event.preventDefault(); first?.focus(); }
  });
  applyShell();

  const scroller = id('storyScroll');
  const refreshScroll = () => { id('jumpLatestBtn').hidden = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 160; };
  scroller.addEventListener('scroll', refreshScroll, { passive: true });
  id('jumpLatestBtn').onclick = () => { scroller.scrollTo({ top: scroller.scrollHeight, behavior: view.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth' }); };
  const dock = id('composerDock');
  const measureComposer = () => {
    id('workspaceMain').style.setProperty('--composer-space', `${Math.ceil(dock.getBoundingClientRect().height) + 20}px`); refreshScroll();
  };
  const observer = new view.ResizeObserver(measureComposer); observer.observe(dock);
  view.addEventListener('pagehide', event => { if (!event.persisted) observer.disconnect(); });
  function updateComposer() {
    const input = id('composerInput'), count = Array.from(input.value).length;
    input.style.height = 'auto'; input.style.height = `${Math.min(160, Math.max(52, input.scrollHeight))}px`;
    id('actionLength').textContent = `${count} / 2000`;
    id('actionLength').classList.toggle('over-limit', count > 2000);
    input.setAttribute('aria-invalid', String(count > 2000));
    measureComposer();
  }
  return { refreshScroll, updateComposer };
}
