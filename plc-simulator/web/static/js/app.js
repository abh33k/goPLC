let ws = null;
let reconnectAttempts = 0;
const maxReconnectAttempts = 10;
let plcData = { PLC1: null, PLC2: null };
let prevState = { PLC1: '', PLC2: '' };
let selectedStation = '51';
let pendingPrintCallback = false;
let statusTimers = { m1: null, m2: null };
let preset = { M1: {}, M2: {} };
let emergencyStopActive = false;

const stateColors = {
    'IDLE': '#9a9898',
    'LOGGED_IN': '#007aff',
    'OBD_SELECTED': '#007aff',
    'SAMPLE_CONFIRMED': '#007aff',
    'LINE_CLEARED': '#30d158',
    'PREPARED': '#30d158',
    'RUNNING': '#007aff',
    'CYCLE_COMPLETED': '#30d158'
};

document.addEventListener('DOMContentLoaded', () => {
    renderDefaultScreens();
    loadPreset();
    connectWebSocket();
});

function parseINI(text) {
    const result = {};
    let section = null;
    for (const rawLine of text.split(/\r?\n/)) {
        const line = rawLine.trim();
        if (!line || line.startsWith(';') || line.startsWith('#')) continue;
        const secMatch = line.match(/^\[([^\]]+)\]$/);
        if (secMatch) { section = secMatch[1]; result[section] = result[section] || {}; continue; }
        if (!section) continue;
        const idx = line.indexOf('=');
        if (idx === -1) continue;
        const key = line.slice(0, idx).trim().toLowerCase();
        const value = line.slice(idx + 1).trim();
        result[section][key] = value;
    }
    return result;
}

async function loadPreset() {
    try {
        const res = await fetch('/static/preset.ini?t=' + Date.now());
        if (!res.ok) return;
        preset = parseINI(await res.text());
    } catch (e) {
        console.warn('Preset not loaded:', e);
        return;
    }

    if (plcData.PLC1) { updateM1Panel(plcData.PLC1); } else { renderM1Screen('IDLE', {}); renderM1Variables('IDLE', {}); }
    if (plcData.PLC2) { updateM2Panel(plcData.PLC2); } else { renderM2Screen('IDLE', {}); renderM2Variables('IDLE', {}); }
}

function applyPresetToM1() {
    const p = preset.M1 || {};
    const set = (id, val) => { const el = document.getElementById(id); if (el && val !== undefined && val !== '') el.value = val; };
    set('m1-username', p.username);
    set('m1-password', p.password);
    set('m1-obd', p.obd);
    set('m1-mat', p.mat);
    set('m1-lot', p.lot);
    set('m1-qty', p.qty);
    if (p.workstation === '51' || p.workstation === '52') {
        selectedStation = p.workstation;
        document.querySelectorAll('.station-btn').forEach(b => {
            b.classList.toggle('active', (b.getAttribute('onclick') || '').includes(`'${p.workstation}'`));
        });
    }
}

function applyPresetToM2() {
    const p = preset.M2 || {};
    const set = (id, val) => { const el = document.getElementById(id); if (el && val !== undefined && val !== '') el.value = val; };
    set('m2-username', p.username);
    set('m2-password', p.password);
}

function renderDefaultScreens() {
    prevState.PLC1 = 'IDLE';
    prevState.PLC2 = 'IDLE';
    renderM1Screen('IDLE', {});
    renderM1Variables('IDLE', {});
    renderM2Screen('IDLE', {});
    renderM2Variables('IDLE', {});
}

function connectWebSocket() {
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${protocol}//${window.location.host}/ws`;
    ws = new WebSocket(wsUrl);

    ws.onopen = () => {
        console.log('WebSocket connected');
        updateConnectionStatus(true);
        reconnectAttempts = 0;
    };

    ws.onmessage = (event) => {
        try {
            const data = JSON.parse(event.data);
            if (data.plc && data.success !== undefined) {
                handleActionResponse(data);
            } else {
                handlePLCUpdate(data);
            }
        } catch (e) {
            console.error('Error parsing message:', e);
        }
    };

    ws.onclose = () => {
        console.log('WebSocket disconnected');
        updateConnectionStatus(false);
        attemptReconnect();
    };

    ws.onerror = (error) => {
        console.error('WebSocket error:', error);
    };
}

function attemptReconnect() {
    if (reconnectAttempts < maxReconnectAttempts) {
        reconnectAttempts++;
        setTimeout(connectWebSocket, 2000);
    }
}

function updateConnectionStatus(connected) {
    const dot = document.getElementById('statusDot');
    const text = document.getElementById('statusText');
    if (connected) {
        dot.classList.remove('disconnected');
        text.textContent = 'Connected';
    } else {
        dot.classList.add('disconnected');
        text.textContent = 'Disconnected';
    }
}

function showStatus(plc, message, type) {
    const id = plc === 'PLC1' ? 'm1-message' : 'm2-message';
    const key = plc === 'PLC1' ? 'm1' : 'm2';
    const el = document.getElementById(id);
    if (!el) return;

    if (statusTimers[key]) clearTimeout(statusTimers[key]);

    el.className = 'panel-message ' + type;
    el.textContent = message;

    const timeout = type === 'error' ? 5000 : 3000;
    statusTimers[key] = setTimeout(() => {
        el.className = 'panel-message';
        el.textContent = '';
    }, timeout);
}

function handlePLCUpdate(data) {
    if (data.PLC1) {
        const changed = data.PLC1.state !== prevState.PLC1;
        plcData.PLC1 = data.PLC1;
        if (changed) {
            prevState.PLC1 = data.PLC1.state;
            updateM1Panel(data.PLC1);
        } else {
            updateM1Dynamic(data.PLC1);
        }
    }
    if (data.PLC2) {
        const changed = data.PLC2.state !== prevState.PLC2;
        plcData.PLC2 = data.PLC2;
        if (changed) {
            prevState.PLC2 = data.PLC2.state;
            updateM2Panel(data.PLC2);
        } else {
            updateM2Dynamic(data.PLC2);
        }
    }
}

function handleActionResponse(resp) {
    if (!resp.success && resp.error) {
        showStatus(resp.plc, resp.error, 'error');
    }

    if (resp.plc === 'PLC1' && pendingPrintCallback) {
        pendingPrintCallback = false;
        if (resp.success) {
            const btn = document.getElementById('m1-confirm-btn');
            if (btn) btn.disabled = false;
            const msg = document.getElementById('m1-message');
            const status = document.getElementById('m1-print-status');
            if (status) {
                status.innerHTML = '<span style="color:#30d158">[+] Print Successful</span>';
            } else if (msg) {
                msg.className = 'panel-message success';
                msg.innerHTML = '<span style="color:#30d158">[+] Print Successful</span>';
            }
        }
    }
}

function updateM1Panel(resp) {
    const state = resp.state;
    const d = resp.data || {};

    renderM1Screen(state, d);
    renderM1Variables(state, d);
}

function updateM1Dynamic(resp) {
    const state = resp.state;
    const d = resp.data || {};

    if (state === 'RUNNING') {
        renderM1Screen(state, d);
        renderM1Variables(state, d);
    }
}

function renderM1Screen(state, d) {
    const color = stateColors[state] || '#9a9898';
    const user = document.getElementById('m1-user');
    const main = document.getElementById('m1-main');
    const msg = document.getElementById('m1-message');
    const stateBar = document.getElementById('m1-state');

    const logoutDisabled = state === 'RUNNING' || state === 'CYCLE_COMPLETED';
    user.innerHTML = state !== 'IDLE' && d.operator
        ? `<span class="user-name">Operator: <strong>${d.operator}</strong></span>
           <button class="btn btn-logout" onclick="m1Logout()" ${logoutDisabled ? 'disabled' : ''}>Logout</button>`
        : '';

    stateBar.innerHTML = `<span style="color: ${color}">[M1] ${state}</span>`;

    switch(state) {
        case 'IDLE':
            main.innerHTML = `
                <h3 style="color: ${color}">OPERATOR LOGIN</h3>
                <div class="form-group"><label>Username</label><input type="text" id="m1-username" placeholder="Enter username"></div>
                <div class="form-group"><label>Password</label><input type="password" id="m1-password" placeholder="Enter password"></div>
                <button class="btn btn-primary" onclick="m1Login()">Login</button>`;
            msg.innerHTML = '';
            msg.className = 'panel-message';
            break;
        case 'LOGGED_IN':
            main.innerHTML = `
                <h3 style="color: ${color}">SELECT OBD & STATION</h3>
                <div class="form-group"><label>OBD Code (max 50 chars)</label><input type="text" id="m1-obd" maxlength="50" placeholder="Enter OBD code"></div>
                <div class="form-group"><label>Workstation</label>
                    <div class="station-selector">
                        <button class="station-btn active" onclick="selectStation(this, '51')"><span class="station-num">51</span><span class="station-text">Big Label</span></button>
                        <button class="station-btn" onclick="selectStation(this, '52')"><span class="station-num">52</span><span class="station-text">Small Label</span></button>
                    </div>
                </div>
                <button class="btn btn-primary" onclick="m1SelectOBD()">Submit</button>`;
            msg.innerHTML = '';
            msg.className = 'panel-message';
            break;
        case 'OBD_SELECTED':
            main.innerHTML = `
                <h3 style="color: ${color}">PRINT & CONFIRM</h3>
                <p>OBD: <strong>${d.obd || '---'}</strong> | Station: <strong>${d.workstation || '---'}</strong></p>
                <div class="btn-row">
                    <button class="btn btn-primary" onclick="m1PrintSample()">Print Sample</button>
                    <button class="btn btn-success" id="m1-confirm-btn" onclick="m1ConfirmSample()" disabled>Confirm Sample</button>
                </div>`;
            msg.innerHTML = `Status: <span id="m1-print-status">Ready to print</span>`;
            msg.className = 'panel-message';
            break;
        case 'SAMPLE_CONFIRMED':
            main.innerHTML = `
                <h3 style="color: ${color}">LINE CLEARANCE</h3>
                <button class="btn btn-primary" onclick="m1ClearLine()">Clear Line</button>`;
            msg.innerHTML = 'Sample confirmed. Confirm the line has been cleared of old labels.';
            msg.className = 'panel-message info';
            break;
        case 'LINE_CLEARED':
            main.innerHTML = `
                <h3 style="color: ${color}">PREPARE PRINT</h3>
                <div class="form-group"><label>MAT (Material Code)</label><input type="text" id="m1-mat" maxlength="50" placeholder="Enter material code"></div>
                <div class="form-group"><label>LOT (Batch Code)</label><input type="text" id="m1-lot" maxlength="50" placeholder="Enter batch code"></div>
                <div class="form-group"><label>Quantity</label><input type="number" id="m1-qty" min="1" placeholder="Number of labels"></div>
                <button class="btn btn-primary" onclick="m1PreparePrint()">Prepare Print</button>`;
            msg.innerHTML = '';
            msg.className = 'panel-message';
            break;
        case 'PREPARED':
            main.innerHTML = `
                <h3 style="color: ${color}">READY TO RUN</h3>
                <button class="btn btn-success" onclick="startBothCycles()">Start Cycle</button>`;
            msg.innerHTML = 'Print prepared. Waiting to start cycle...';
            msg.className = 'panel-message info';
            break;
        case 'RUNNING':
            const elapsed = formatTime(d.elapsedTimeMs || 0);
            const cycle = formatTime(d.cycleTimeMs || 0);
            const pct = d.cycleTimeMs > 0 ? Math.min(100, Math.round((d.elapsedTimeMs / d.cycleTimeMs) * 100)) : 0;
            main.innerHTML = `
                <h3 style="color: ${color}">RUNNING CYCLE</h3>
                <div class="cycle-timer">
                    <div class="timer-value">${elapsed} / ${cycle}</div>
                    <div class="progress-bar"><div class="progress-fill" style="width: ${pct}%">${pct}%</div></div>
                </div>`;
            msg.innerHTML = '';
            msg.className = 'panel-message';
            break;
        case 'CYCLE_COMPLETED':
            main.innerHTML = `
                <h3 style="color: ${color}">CYCLE COMPLETED</h3>
                <div class="btn-row">
                    <button class="btn btn-success" onclick="m1RunSameOBD()">Run with Same OBD</button>
                    <button class="btn btn-primary" onclick="m1RunNewOBD()">Run with New OBD</button>
                </div>`;
            msg.innerHTML = `Completed ${d.quantity || 0} labels.`;
            msg.className = 'panel-message success';
            break;
    }

    applyPresetToM1();
}

function renderM1Variables(state, d) {
    const vars = document.getElementById('m1-vars');
    const rows = [
        { label: 'OBD', value: d.obd || '[TBC]' },
        { label: 'Workstation', value: d.workstation || '[TBC]' },
        { label: 'MAT', value: d.mat || '[TBC]' },
        { label: 'LOT', value: d.lot || '[TBC]' },
        { label: 'QTY', value: d.quantity > 0 ? `${d.quantity}` : '[TBC]' },
        { label: 'BatchCard', value: d.bcid || '[TBC]' },
        { label: 'ClearID', value: d.clearID || '[TBC]' }
    ];
    vars.innerHTML = rows.map(i =>
        `<div class="var-row"><span class="var-label">${i.label}</span><span class="var-value ${i.value === '[TBC]' ? 'inactive' : 'active'}">${i.value}</span></div>`
    ).join('');
}

function updateM2Panel(resp) {
    const state = resp.state;
    const d = resp.data || {};

    renderM2Screen(state, d);
    renderM2Variables(state, d);
}

function updateM2Dynamic(resp) {
    const state = resp.state;
    const d = resp.data || {};

    if (state === 'RUNNING') {
        renderM2Screen(state, d);
        renderM2Variables(state, d);
    }
}

function renderM2Screen(state, d) {
    const color = stateColors[state] || '#9a9898';
    const user = document.getElementById('m2-user');
    const main = document.getElementById('m2-main');
    const msg = document.getElementById('m2-message');
    const stateBar = document.getElementById('m2-state');

    const logoutDisabled = state === 'RUNNING' || state === 'CYCLE_COMPLETED';
    user.innerHTML = state !== 'IDLE' && d.operator
        ? `<span class="user-name">Operator: <strong>${d.operator}</strong></span>
           <button class="btn btn-logout" onclick="m2Logout()" ${logoutDisabled ? 'disabled' : ''}>Logout</button>`
        : '';

    stateBar.innerHTML = `<span style="color: ${color}">[M2] ${state}</span>`;

    switch(state) {
        case 'IDLE':
            main.innerHTML = `
                <h3 style="color: ${color}">OPERATOR LOGIN</h3>
                <div class="form-group"><label>Username</label><input type="text" id="m2-username" placeholder="Enter username"></div>
                <div class="form-group"><label>Password</label><input type="password" id="m2-password" placeholder="Enter password"></div>
                <button class="btn btn-primary" onclick="m2Login()">Login</button>`;
            msg.innerHTML = '';
            msg.className = 'panel-message';
            break;
        case 'LOGGED_IN':
            main.innerHTML = `
                <h3 style="color: ${color}">READY FOR VERIFICATION</h3>`;
            msg.innerHTML = 'Operator logged in. Waiting for M1 to prepare print...';
            msg.className = 'panel-message info';
            break;
        case 'PREPARED':
            main.innerHTML = `
                <h3 style="color: ${color}">PREPARE VERIFY</h3>`;
            msg.innerHTML = 'M1 has prepared print. Ready to verify labels.';
            msg.className = 'panel-message info';
            break;
        case 'RUNNING':
            const elapsed = formatTime(d.elapsedTimeMs || 0);
            const cycle = formatTime(d.cycleTimeMs || 0);
            const pct = d.cycleTimeMs > 0 ? Math.min(100, Math.round((d.elapsedTimeMs / d.cycleTimeMs) * 100)) : 0;
            main.innerHTML = `
                <h3 style="color: ${color}">RUNNING VERIFICATION</h3>
                <div class="cycle-timer">
                    <div class="timer-value">${elapsed} / ${cycle}</div>
                    <div class="progress-bar"><div class="progress-fill" style="width: ${pct}%">${pct}%</div></div>
                </div>`;
            msg.innerHTML = '';
            msg.className = 'panel-message';
            break;
        case 'CYCLE_COMPLETED':
            main.innerHTML = `
                <h3 style="color: ${color}">CYCLE COMPLETED</h3>
                <button class="btn btn-success" onclick="m2Acknowledge()">Acknowledge Completion</button>`;
            msg.innerHTML = 'Verification cycle completed.';
            msg.className = 'panel-message success';
            break;
    }

    applyPresetToM2();
}

function renderM2Variables(state, d) {
    const vars = document.getElementById('m2-vars');
    const rows = [
        { label: 'OBD', value: d.obd || '[TBC]' },
        { label: 'Workstation', value: d.workstation || '[TBC]' },
        { label: 'MAT', value: d.mat || '[TBC]' },
        { label: 'LOT', value: d.lot || '[TBC]' },
        { label: 'QTY', value: d.quantity > 0 ? `${d.quantity}` : '[TBC]' },
        { label: 'BatchCard', value: d.bcid || '[TBC]' },
        { label: 'ClearID', value: d.clearID || '[TBC]' }
    ];
    vars.innerHTML = rows.map(i =>
        `<div class="var-row"><span class="var-label">${i.label}</span><span class="var-value ${i.value === '[TBC]' ? 'inactive' : 'active'}">${i.value}</span></div>`
    ).join('');
}

function formatTime(ms) {
    const totalSeconds = Math.floor(ms / 1000);
    const h = Math.floor(totalSeconds / 3600);
    const m = Math.floor((totalSeconds % 3600) / 60);
    const s = totalSeconds % 60;
    return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}

function sendAction(plc, action, data = {}) {
    if (!ws || ws.readyState !== WebSocket.OPEN) {
        showStatus(plc, 'Not connected to server', 'error');
        return;
    }
    ws.send(JSON.stringify({ plc, action, data }));
}

function showSystemStatus(message) {
    const status = document.getElementById('system-status');
    if (status) status.textContent = message;
}

function resetSystem() {
    showSystemStatus('RESET SYSTEM is not implemented');
}

function toggleEmergencyStop() {
    emergencyStopActive = !emergencyStopActive;
    const button = document.getElementById('emergency-stop-btn');
    if (button) {
        button.classList.toggle('estop-active', emergencyStopActive);
        button.setAttribute('aria-pressed', emergencyStopActive ? 'true' : 'false');
    }
    showSystemStatus(emergencyStopActive ? 'E-STOP is active (dummy)' : 'E-STOP is reset (dummy)');
}

function m1Login() {
    const u = document.getElementById('m1-username').value;
    const p = document.getElementById('m1-password').value;
    if (!u) { showStatus('PLC1', 'Enter username', 'error'); return; }
    sendAction('PLC1', 'login', { username: u, password: p });
}

function m2Login() {
    const u = document.getElementById('m2-username').value;
    const p = document.getElementById('m2-password').value;
    if (!u) { showStatus('PLC2', 'Enter username', 'error'); return; }
    sendAction('PLC2', 'login', { username: u, password: p });
}

function m1SelectOBD() {
    const obd = document.getElementById('m1-obd').value;
    if (!obd) { showStatus('PLC1', 'Enter OBD code', 'error'); return; }
    sendAction('PLC1', 'selectOBD', { obd, workstation: selectedStation });
}

function selectStation(btn, val) {
    selectedStation = val;
    document.querySelectorAll('.station-btn').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
}

function m1PrintSample() {
    sendAction('PLC1', 'printSample');
    pendingPrintCallback = true;
}

function m1ConfirmSample() {
    sendAction('PLC1', 'confirmSample');
}

function m1ClearLine() {
    sendAction('PLC1', 'clearLine');
}

function m1PreparePrint() {
    const mat = document.getElementById('m1-mat').value;
    const lot = document.getElementById('m1-lot').value;
    const qty = document.getElementById('m1-qty').value;
    if (!mat) { showStatus('PLC1', 'Enter Material Code (MAT)', 'error'); return; }
    if (!lot) { showStatus('PLC1', 'Enter Batch Code (LOT)', 'error'); return; }
    if (!qty || parseInt(qty) < 1) { showStatus('PLC1', 'Enter valid Quantity', 'error'); return; }
    sendAction('PLC1', 'preparePrint', { mat, lot, quantity: parseInt(qty) });
}

function m1RunSameOBD() {
    sendAction('PLC1', 'runSameOBD');
}

function m1RunNewOBD() {
    sendAction('PLC1', 'runNewOBD');
}

function m1Logout() {
    sendAction('PLC1', 'logout');
}

function m2Logout() {
    sendAction('PLC2', 'logout');
}

function m2Acknowledge() {
    sendAction('PLC2', 'acknowledgeCompletion');
}

function startBothCycles() {
    sendAction('PLC1', 'startBothCycles', { cycleTimeMs: 30000 });
}
