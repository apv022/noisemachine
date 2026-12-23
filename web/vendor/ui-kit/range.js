// Filled range track: keeps --ui-fill in step with a .ui-range's value.
//   import {bindRange} from '/ui/js/range.js';
//   const fill = bindRange(input);   // call fill() after setting input.value from code
// init(root) binds every .ui-range and returns destroy().

export function bindRange(input) {
  const update = () => {
    const min = Number(input.min || 0), max = Number(input.max || 100), v = Number(input.value);
    const pct = max > min ? Math.min(100, Math.max(0, ((v - min) / (max - min)) * 100)) : 0;
    input.style.setProperty('--ui-fill', pct + '%');
  };
  input.addEventListener('input', update);
  update();
  update.destroy = () => input.removeEventListener('input', update);
  return update;
}

export function init(root = document) {
  const bound = [...root.querySelectorAll('input.ui-range')].map(bindRange);
  return function destroy() { bound.forEach(u => u.destroy()); };
}
