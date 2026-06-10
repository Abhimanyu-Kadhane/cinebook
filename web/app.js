// ── Identity ──────────────────────────────────────────────────────────────────
const userID = 'user-' + Math.random().toString(36).slice(2, 8);
document.getElementById('userIDDisplay').textContent = userID;

// ── State ─────────────────────────────────────────────────────────────────────
let ws           = null;
let currentHall  = null;
let heldSeat     = null;
let holdInterval = null;
let holdSeconds  = 60;
const HOLD_TTL   = 60;

// Seat state map: seatID → 'EMPTY' | 'HOLD' | 'MINE' | 'BOOKED'
const seatStates = {};

// ── Halls config (mirrors server-side hall.go) ────────────────────────────────
const HALLS = [
  { id: 'hall-1', name: 'Rajkamal Hall', subtitle: '5 rows · 8 cols' },
  { id: 'hall-2', name: 'Galaxy Hall',   subtitle: '6 rows · 10 cols' },
  { id: 'hall-3', name: 'Inox Hall',     subtitle: '4 rows · 6 cols' },
];

// ── Boot ──────────────────────────────────────────────────────────────────────
window.addEventListener('DOMContentLoaded', () => {
  renderHallList();
});

// ── Hall list ─────────────────────────────────────────────────────────────────
function renderHallList() {
  const list = document.getElementById('hallList');
  list.innerHTML = HALLS.map(h => `
    <div class="hall-card" id="hall-card-${h.id}" onclick="joinHall('${h.id}')">
      <div class="hall-card-name">${h.name}</div>
      <div class="hall-card-sub">${h.subtitle}</div>
    </div>
  `).join('');
}

// ── Join a hall ───────────────────────────────────────────────────────────────
function joinHall(hallID) {
  if (currentHall === hallID) return;

  // Release existing hold if switching halls
  if (heldSeat && currentHall) {
    doRelease(currentHall, heldSeat);
  }
  clearHoldTimer();
  resetPanel();

  // Update sidebar active state
  document.querySelectorAll('.hall-card').forEach(c => c.classList.remove('active'));
  document.getElementById(`hall-card-${hallID}`)?.classList.add('active');

  currentHall = hallID;

  // Close previous WS
  if (ws) {
    ws.onclose = null; // don't trigger auto-reconnect
    ws.close();
  }

  // Render loading skeletons while we wait for HALL_STATE
  renderSkeletons(hallID);

  // Connect WebSocket
  const wsURL = `ws://${location.host}/ws?hallID=${hallID}&userID=${userID}`;
  ws = new WebSocket(wsURL);

  ws.onopen = () => {
    setDot('connected');
  };

  ws.onmessage = (evt) => {
    const msg = JSON.parse(evt.data);
    if (msg.type === 'HALL_STATE') {
      applyFullState(msg.seats);
      showStats();
    } else if (msg.type === 'SEAT_UPDATE') {
      applySeatUpdate(msg.seatID, msg.state);
      showStats();
    }
  };

  ws.onerror = () => setDot('error');

  ws.onclose = () => {
    setDot('');
    toast('Disconnected from hall', 'error');
  };

  // Show screen
  const glow = document.getElementById('screenGlow');
  glow.innerHTML = `
    <div class="screen-label">S C R E E N</div>
    <div class="screen-bar"></div>
    <div class="screen-sweep"></div>
  `;
  glow.classList.add('visible');
}

// ── Render skeleton seats (while loading) ─────────────────────────────────────
function renderSkeletons(hallID) {
  const hall = HALLS.find(h => h.id === hallID);
  if (!hall) return;
  const [rows, cols] = hall.subtitle.match(/\d+/g).map(Number);
  renderGrid(hallID, generateSeatIDs(rows, cols).map(id => ({ id, state: 'loading' })));
}

// ── Generate seat IDs (mirrors server hall.go GenerateSeatIDs) ────────────────
function generateSeatIDs(rows, cols) {
  const ids = [];
  for (let r = 0; r < rows; r++) {
    const rowLetter = String.fromCharCode(65 + r);
    for (let c = 1; c <= cols; c++) ids.push(rowLetter + c);
  }
  return ids;
}

// ── Apply full hall snapshot ──────────────────────────────────────────────────
function applyFullState(seats) {
  // Rebuild seatStates map
  Object.keys(seatStates).forEach(k => delete seatStates[k]);
  seats.forEach(s => {
    seatStates[s.id] = s.id === heldSeat ? 'MINE' : s.state;
  });

  // Re-render entire grid
  const hall = HALLS.find(h => h.id === currentHall);
  if (!hall) return;
  renderGrid(currentHall, seats.map(s => ({
    id: s.id,
    state: s.id === heldSeat ? 'MINE' : s.state
  })));
}

// ── Apply single seat update ──────────────────────────────────────────────────
function applySeatUpdate(seatID, state) {
  // Don't overwrite our own mine marker unless it's been booked/cleared
  if (seatID === heldSeat && state === 'HOLD') state = 'MINE';

  seatStates[seatID] = state;
  updateSeatElement(seatID, state);
}

// ── Render full seat grid ─────────────────────────────────────────────────────
function renderGrid(hallID, seats) {
  const hall = HALLS.find(h => h.id === hallID);
  if (!hall) return;
  const [rows, cols] = hall.subtitle.match(/\d+/g).map(Number);

  const wrap = document.getElementById('gridWrap');
  wrap.innerHTML = '';

  // Group seats into rows
  for (let r = 0; r < rows; r++) {
    const rowLetter = String.fromCharCode(65 + r);
    const rowSeats  = seats.slice(r * cols, (r + 1) * cols);

    const rowEl = document.createElement('div');
    rowEl.className = 'seat-row';

    // Row label
    const lbl = document.createElement('div');
    lbl.className = 'row-label';
    lbl.textContent = rowLetter;
    rowEl.appendChild(lbl);

    // Aisle spacer after col 4 (for halls with > 6 cols)
    const hasAisle = cols > 6;
    const aislePos = Math.ceil(cols / 2);

    rowSeats.forEach((seat, i) => {
      if (hasAisle && i === aislePos) {
        const spacer = document.createElement('div');
        spacer.className = 'row-spacer';
        rowEl.appendChild(spacer);
      }
      rowEl.appendChild(makeSeatEl(seat.id, seat.state));
    });

    wrap.appendChild(rowEl);
  }

  // Hide empty state
  document.getElementById('emptyState')?.remove();
}

// ── Create seat DOM element ───────────────────────────────────────────────────
function makeSeatEl(seatID, state) {
  const el = document.createElement('div');
  el.className = `seat ${state}`;
  el.id        = `seat-${seatID}`;
  el.title     = seatID;
  el.textContent = seatID;

  if (state === 'EMPTY') {
    el.addEventListener('click', () => requestHold(seatID));
  }
  return el;
}

// ── Update a single seat element ──────────────────────────────────────────────
function updateSeatElement(seatID, state) {
  const el = document.getElementById(`seat-${seatID}`);
  if (!el) return;

  el.className = `seat ${state}`;
  el.onclick = null;
  if (state === 'EMPTY') {
    el.addEventListener('click', () => requestHold(seatID));
  }
}

// ── Request a hold on a seat ──────────────────────────────────────────────────
async function requestHold(seatID) {
  if (heldSeat) {
    toast('You already have a seat on hold', 'error');
    return;
  }
  if (!currentHall) return;

  // Optimistically show as loading
  const el = document.getElementById(`seat-${seatID}`);
  if (el) { el.className = 'seat loading'; el.onclick = null; }

  try {
    const res = await fetch('/api/seats/hold', {
      method:  'POST',
      headers: { 'Content-Type': 'application/json' },
      body:    JSON.stringify({ hallID: currentHall, seatID, userID }),
    });
    const data = await res.json();

    if (data.ok) {
      heldSeat = seatID;
      seatStates[seatID] = 'MINE';
      updateSeatElement(seatID, 'MINE');
      startHoldTimer(seatID);
      showPanelHold(seatID);
      toast(`Held ${seatID} for 60 seconds`, 'success');
    } else {
      // Server rejected — revert to real state from our map
      const realState = seatStates[seatID] || 'HOLD';
      updateSeatElement(seatID, realState);
      toast(data.error || 'Seat already taken', 'error');
    }
  } catch {
    updateSeatElement(seatID, seatStates[seatID] || 'EMPTY');
    toast('Connection error', 'error');
  }
}

// ── Confirm booking ───────────────────────────────────────────────────────────
async function confirmBooking() {
  const name  = document.getElementById('nameInput').value.trim();
  const email = document.getElementById('emailInput').value.trim();
  const phone = document.getElementById('phoneInput').value.trim();

  if (!name || !email || !phone) {
    toast('Please fill all fields', 'error');
    return;
  }
  if (!heldSeat) { toast('No seat on hold', 'error'); return; }

  const btn = document.getElementById('confirmBtn');
  btn.disabled = true;
  document.getElementById('confirmBtnText').textContent = 'Processing…';

  try {
    const res = await fetch('/api/seats/confirm', {
      method:  'POST',
      headers: { 'Content-Type': 'application/json' },
      body:    JSON.stringify({
        hallID: currentHall,
        seatID: heldSeat,
        userID,
        name, email, phone,
      }),
    });
    const data = await res.json();

    if (data.ok) {
      const bookedSeat = heldSeat;
      clearHoldTimer();
      showPanelConfirmed(data.bookingID, currentHall, bookedSeat);
      heldSeat = null;
      toast(`Booking confirmed! ${data.bookingID}`, 'success');
    } else {
      toast(data.error || 'Booking failed', 'error');
      btn.disabled = false;
      document.getElementById('confirmBtnText').textContent = 'Confirm booking';
    }
  } catch {
    toast('Connection error', 'error');
    btn.disabled = false;
    document.getElementById('confirmBtnText').textContent = 'Confirm booking';
  }
}

// ── Release hold ──────────────────────────────────────────────────────────────
async function releaseHold() {
  if (!heldSeat) return;
  const seat = heldSeat;
  heldSeat = null;
  clearHoldTimer();
  resetPanel();
  await doRelease(currentHall, seat);
}

async function doRelease(hallID, seatID) {
  try {
    await fetch('/api/seats/release', {
      method:  'POST',
      headers: { 'Content-Type': 'application/json' },
      body:    JSON.stringify({ hallID, seatID, userID }),
    });
  } catch { /* ignore */ }
}

// ── Hold timer ────────────────────────────────────────────────────────────────
function startHoldTimer(seatID) {
  clearHoldTimer();
  holdSeconds = HOLD_TTL;
  const arc   = document.getElementById('timerArc');
  const text  = document.getElementById('timerText');
  const CIRC  = 2 * Math.PI * 34; // 213.6

  holdInterval = setInterval(() => {
    holdSeconds--;
    if (text) text.textContent = holdSeconds + 's';

    // Update ring: stroke-dashoffset goes from 0 → CIRC as time runs out
    const progress = holdSeconds / HOLD_TTL;
    if (arc) {
      arc.style.strokeDashoffset = CIRC * (1 - progress);
      if (holdSeconds <= 15) arc.classList.add('urgent');
    }

    if (holdSeconds <= 0) {
      clearHoldTimer();
      heldSeat = null;
      resetPanel();
      updateSeatElement(seatID, 'EMPTY');
      seatStates[seatID] = 'EMPTY';
      toast('Hold expired', 'error');
    }
  }, 1000);
}

function clearHoldTimer() {
  if (holdInterval) { clearInterval(holdInterval); holdInterval = null; }
  holdSeconds = HOLD_TTL;
}

// ── Stats ─────────────────────────────────────────────────────────────────────
function showStats() {
  const counts = { avail: 0, held: 0, booked: 0 };
  Object.values(seatStates).forEach(s => {
    if (s === 'EMPTY')           counts.avail++;
    else if (s === 'HOLD' || s === 'MINE') counts.held++;
    else if (s === 'BOOKED')     counts.booked++;
  });
  document.getElementById('sidebarStats').style.display = 'grid';
  document.getElementById('statAvail').textContent  = counts.avail;
  document.getElementById('statHeld').textContent   = counts.held;
  document.getElementById('statBooked').textContent = counts.booked;
}

// ── Panel states ──────────────────────────────────────────────────────────────
function showPanelHold(seatID) {
  document.getElementById('panelIdle').style.display      = 'none';
  document.getElementById('panelHold').style.display      = 'flex';
  document.getElementById('panelConfirmed').style.display = 'none';
  document.getElementById('panelSeatBadge').textContent   = seatID;

  // Reset form
  document.getElementById('nameInput').value  = '';
  document.getElementById('emailInput').value = '';
  document.getElementById('phoneInput').value = '';
  document.getElementById('confirmBtn').disabled = false;
  document.getElementById('confirmBtnText').textContent = 'Confirm booking';

  // Reset timer ring
  const arc = document.getElementById('timerArc');
  if (arc) { arc.style.strokeDashoffset = '0'; arc.classList.remove('urgent'); }
  const txt = document.getElementById('timerText');
  if (txt) txt.textContent = '60s';
}

function showPanelConfirmed(bookingID, hallID, seatID) {
  document.getElementById('panelIdle').style.display      = 'none';
  document.getElementById('panelHold').style.display      = 'none';
  document.getElementById('panelConfirmed').style.display = 'flex';

  const hall = HALLS.find(h => h.id === hallID);
  document.getElementById('confirmedID').textContent   = bookingID;
  document.getElementById('confirmedMeta').textContent =
    `${hall ? hall.name : hallID} · Seat ${seatID}`;
}

function resetPanel() {
  document.getElementById('panelIdle').style.display      = 'flex';
  document.getElementById('panelHold').style.display      = 'none';
  document.getElementById('panelConfirmed').style.display = 'none';
}

// ── WebSocket dot indicator ───────────────────────────────────────────────────
function setDot(state) {
  const dot = document.getElementById('wsDot');
  dot.className = 'dot' + (state ? ' ' + state : '');
}

// ── Toast ─────────────────────────────────────────────────────────────────────
let toastTimer = null;
function toast(msg, type = '') {
  const el = document.getElementById('toast');
  el.textContent = msg;
  el.className   = 'toast show' + (type ? ' ' + type : '');
  if (toastTimer) clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.className = 'toast'; }, 3200);
}