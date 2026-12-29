import { sync } from './dom.ts';
import { clock } from './format.ts';
import type { Choice, Snapshot } from './model.ts';
import { board, chosen, fleet, summary } from './view.ts';

const choice: Choice = { instance: decodeURIComponent(location.hash.slice(1)), issue: null, filter: '', raw: false };
let snapshot: Snapshot | null = null;
let source: EventSource | null = null;

function byId(id: string): HTMLElement {
  const element = document.getElementById(id);
  if (!element) throw new Error(`the page has no #${id}`);
  return element;
}

function put(id: string, text: string): void {
  const element = byId(id);
  if (element.textContent !== text) element.textContent = text;
}

function paint(): void {
  if (!snapshot) return;
  document.title = `${chosen(snapshot, choice)?.name ?? 'No instance'} · Fedor`;
  put('meta', summary(snapshot));
  sync(byId('fleet'), fleet(snapshot, choice));
  sync(byId('main'), board(snapshot, choice, Date.now()));
}

function live(on: boolean, text: string): void {
  byId('live').classList.toggle('on', on);
  put('live', text);
}

function heard(): void {
  live(true, 'live');
  put('stamp', clock(Date.now()));
  paint();
}

/** The program reads the state only while a stream is open. */
function connect(): void {
  source?.close();
  source = null;
  if (document.hidden) return;
  source = new EventSource('/api/stream');
  source.addEventListener('snapshot', (event: MessageEvent<string>) => {
    snapshot = JSON.parse(event.data) as Snapshot;
    heard();
  });
  source.addEventListener('same', heard);
  source.addEventListener('error', () => {
    live(false, 'no connection, what you see is old');
  });
}

document.addEventListener('click', (event) => {
  const button = event.target instanceof Element ? event.target.closest('button') : null;
  if (button?.dataset['instance']) {
    choice.instance = button.dataset['instance'];
    choice.issue = null;
    history.replaceState(null, '', `#${encodeURIComponent(choice.instance)}`);
  } else if (button?.dataset['issue']) {
    const issue = Number(button.dataset['issue']);
    choice.issue = choice.issue === issue ? null : issue;
  } else {
    return;
  }
  paint();
});

document.addEventListener('input', (event) => {
  if (!(event.target instanceof HTMLInputElement)) return;
  choice.filter = event.target.value;
  paint();
});

// `toggle` does not bubble, so it is caught on the way down.
document.addEventListener('toggle', (event) => {
  if (!(event.target instanceof HTMLDetailsElement) || choice.raw === event.target.open) return;
  choice.raw = event.target.open;
  paint();
}, true);

document.addEventListener('visibilitychange', connect);
connect();
