'use strict';

// Keeps the page clear of the square to put the meter on. That square is a
// window of the app's own, in the middle of the monitor and on top of
// everything (internal/hdr/window_windows.go), so where it is on the page
// depends on where the browser's window is.

const SQUARE = 0.24; // its side, as a share of the monitor's height
const GAP = 20, NARROWEST = 280, WIDEST = 680;

// A browser doesn't say where its page begins on the monitor, or how far it is
// zoomed. The mouse does: it is reported in both places.
let mouseAt = null; // { size, from, last, zoom } while the window stays as it is
const windowNow = () => [outerWidth, outerHeight, innerWidth, innerHeight, screenX, screenY].join();
window.addEventListener('pointermove', (ev) => {
  if (ev.pointerType && ev.pointerType !== 'mouse') return;
  const size = windowNow();
  if (!mouseAt || mouseAt.size !== size) mouseAt = { size, from: ev, zoom: 0 };
  const dx = ev.clientX - mouseAt.from.clientX, dy = ev.clientY - mouseAt.from.clientY;
  if (Math.abs(dx) > 200) mouseAt.zoom = (ev.screenX - mouseAt.from.screenX) / dx;
  else if (Math.abs(dy) > 200) mouseAt.zoom = (ev.screenY - mouseAt.from.screenY) / dy;
  mouseAt.last = ev;
}, { passive: true });

// pageOnMonitor is where the page's corner is on the monitor, and its zoom.
function pageOnMonitor() {
  const size = windowNow();
  const known = mouseAt && mouseAt.size === size ? mouseAt : null;
  const ratio = outerWidth / innerWidth;
  const zoom = (known && known.zoom) || (Math.abs(ratio - 1) < 0.06 ? 1 : ratio);
  const left = screen.availLeft || 0, top = screen.availTop || 0;
  if (known) return { zoom, x: known.last.screenX - known.last.clientX * zoom - left, y: known.last.screenY - known.last.clientY * zoom - top };
  return { zoom, x: screenX + (outerWidth - innerWidth * zoom) / 2 - left, y: screenY + Math.max(0, outerHeight - innerHeight * zoom) - top };
}

// besideSquare is the column for the page, { left, width }, or null if the
// page can stay in the middle of its window, like every other page: because the
// square wouldn't cover it there, or because there is no room beside it. end is
// how far down the page goes.
function besideSquare(page, monitor, inner, end) {
  const side = monitor.height * SQUARE;
  const at = (middle, from) => [(middle - side / 2 - from) / page.zoom, (middle + side / 2 - from) / page.zoom];
  const [left, right] = at(monitor.width / 2, page.x), [top, bottom] = at(monitor.height / 2, page.y);
  const usual = Math.min(WIDEST, inner.width);
  const clear = (a, b) => b <= left - GAP || a >= right + GAP;
  if (bottom < 0 || top > Math.min(inner.height, end) || clear((inner.width - usual) / 2, (inner.width + usual) / 2)) return null;
  const rooms = [[0, Math.min(inner.width, left - GAP)], [Math.max(0, right + GAP), inner.width]];
  const size = ([from, to]) => to - from;
  const onRight = size(rooms[1]) > size(rooms[0]) + 1;
  const [from, to] = rooms[onRight ? 1 : 0];
  if (to - from < NARROWEST) return null; // the text says to move the window
  const width = Math.min(WIDEST, to - from);
  return { left: onRight ? from : to - width, width }; // no further than needed
}

let besideTimer = null;
// keepBeside starts or stops following the window. It can be moved without the
// page being told, so this looks twice a second.
function keepBeside(on) {
  clearInterval(besideTimer);
  besideTimer = on ? setInterval(placeBeside, 500) : null;
  if (on) placeBeside(); else document.body.classList.remove('beside');
}
function placeBeside() {
  const width = document.documentElement.clientWidth; // without the scroll bar
  document.body.classList.remove('beside'); // to see how long the page is in the middle
  const end = document.querySelector('main').getBoundingClientRect().bottom + scrollY;
  const col = besideSquare(pageOnMonitor(), screen, { width, height: innerHeight }, end);
  document.body.classList.toggle('beside', !!col);
  if (!col) return;
  document.body.style.setProperty('--beside-left', Math.round(col.left) + 'px');
  document.body.style.setProperty('--beside-width', Math.round(col.width) + 'px');
}
