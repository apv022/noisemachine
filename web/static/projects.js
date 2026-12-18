import { projectRequest as api } from './api.js';

const $ = id => document.getElementById(id);
function node(tag, text) {
  const el = document.createElement(tag);
  el.textContent = text;
  return el;
}
function card(book) {
  const row = node('article', '');
  row.append(node('h3', book.Name || 'Project unavailable'), node('p', book.Folder));
  const actions = node('section', '');
  function button(text, fn) {
    const b = node('button', text);
    b.className = 'ui-button';
    b.onclick = fn;
    actions.append(b);
  }
  if (book.Exports) {
    row.append(node('p','Exports · '+book.Exports));
    for (const mix of book.Mixes || []) row.append(node('p',mix));
    button('Open', () => run('open', book.Folder));
    button('Rename', () => {
      const name = prompt('Change the display name and keep the same folder', book.Name);
      if (name) run('rename', book.Folder, name);
    });
  }
  if (book.Recent) button('Remove from recent', () => run('forget', book.Folder));
  row.append(actions);
  return row;
}
let busy = false;
async function run(action, folder, name) {
  if (busy) return;
  busy = true;
  $('error').textContent = '';
  try {
    if (action) {
      const result = await api(action, folder, name);
      if (result.url) { location.assign(result.url); return; }
    }
    const {root, roots, books} = await api('list');
    $('root').replaceChildren(...roots.map(path => new Option(path,path,false,path===root)));
    $('path').textContent = root;
    $('books').replaceChildren();
    for (const recent of [true,false]) {
      const group = books.filter(b => b.Recent===recent);
      if (group.length) $('books').append(node('h2', recent ? 'Recent' : 'In this folder'), ...group.map(card));
    }
    if (!books.length) $('books').append(node('p','Create your first song and choose Guided to start with a hum.'));
  } catch (e) { $('error').textContent = e.message; }
  finally { busy = false; }
}
$('create').onsubmit = e => { e.preventDefault(); run('create', '', $('name').value); };
$('root').onchange = e => run('root', e.target.value);
window.addEventListener('pageshow', () => { busy = false; run(); });
