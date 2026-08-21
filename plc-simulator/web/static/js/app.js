let ws = null;
let reconnectAttempts = 0;
const maxReconnectAttempts = 10;
let plcData = { PLC1: null, PLC2: null };
let prevState = { PLC1: '', PLC2: '' };
let prevIncompleteSig = '';
let lastCellData = null;
let selectedStation = '51';
let m1Incomplete = [];
let m1SelectedResume = null;
let pendingPrintCallback = false;
let autoFeedEnabled = false;
let statusTimers = { m1: null, m2: null };
let preset = { M1: {}, M2: {} };

const stateColors = {
    'IDLE': '#9a9898',
    'LOGGED_IN': '#007aff',
    'OBD_SELECTED': '#007aff',
    'SAMPLE_CONFIRMED': '#007aff',
    'LINE_CLEARED': '#30d158',
    'PREPARED': '#30d158',
    'RUNNING': '#007aff',
    'CYCLE_COMPLETED': '#30d158',
    'FAULTED': '#ff3b30'
};

document.addEventListener('DOMContentLoaded', () => {
    renderDefaultScreens();
    loadPreset();
    connectWebSocket();
    setupSpeedControls();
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
    updateIPCStatus('PLC1', undefined);
    updateIPCStatus('PLC2', undefined);
}

function updateIPCStatus(plc, connected) {
    const id = plc === 'PLC1' ? 'm1-ipc-status' : 'm2-ipc-status';
    const el = document.getElementById(id);
    if (!el) return;
    if (connected === true) {
        el.className = 'ipc-status connected';
        el.textContent = 'IPC: CONNECTED';
    } else if (connected === false) {
        el.className = 'ipc-status disconnected';
        el.textContent = 'IPC: DISCONNECTED';
    } else {
        el.className = 'ipc-status checking';
        el.textContent = 'IPC: CHECKING';
    }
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
            } else if (data.type === 'cell') {
                handleCellUpdate(data);
            } else if (data.type === 'event') {
                handleFaultEvent(data);
            } else if (data.type === 'restart') {
                handleRestart(data);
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
        updateIPCStatus('PLC1', undefined);
        updateIPCStatus('PLC2', undefined);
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
        const d = data.PLC1.data || {};
        updateIPCStatus('PLC1', d.ipcConnected);
        updateAutoFeedToggle(!!d.autoFeed);
        updateSpeedControls(d);
        seedDeviceFaults('PLC1', d.activeFaults || {});
        const renderData = Object.assign({}, d, lastCellData ? { cell: lastCellData } : {});
        const resp = { state: data.PLC1.state, data: renderData };
        const incSig = JSON.stringify({
            checked: renderData.incompleteBatchesChecked,
            ids: (renderData.incompleteBatches || []).map(b => b.bcid),
            selected: renderData.selectedResumeBatch || null
        });
        const changed = data.PLC1.state !== prevState.PLC1 || incSig !== prevIncompleteSig;
        prevIncompleteSig = incSig;
        plcData.PLC1 = data.PLC1;
        if (changed) {
            prevState.PLC1 = data.PLC1.state;
            updateM1Panel(resp);
        } else {
            updateM1Dynamic(resp);
        }
    }
    if (data.PLC2) {
        const d = data.PLC2.data || {};
        updateIPCStatus('PLC2', d.ipcConnected);
        seedDeviceFaults('PLC2', d.activeFaults || {});
        const changed = data.PLC2.state !== prevState.PLC2;
        plcData.PLC2 = data.PLC2;
        if (changed) {
            prevState.PLC2 = data.PLC2.state;
            updateM2Panel(data.PLC2);
        } else {
            updateM2Dynamic(data.PLC2);
        }
    }
    updateEstopButton();
}

// handleCellUpdate consumes the high-frequency animation frames (type "cell").
// It caches the latest conveyor snapshot so the low-frequency panel render can
// keep the RUNNING PRINTER/ROBOT readouts populated between panel frames.
function handleCellUpdate(data) {
    const d = data.PLC1 && data.PLC1.data;
    if (!d) return;
    lastCellData = d.cell || lastCellData;
    updateAutoFeedToggle(!!d.autoFeed);
    if (lastCellData && window.setAnimCell) window.setAnimCell(lastCellData);
}

// handleFaultEvent consumes the event-channel pushes (type "event") that fire
// on device fault changes, keeping the fault panel in sync without waiting for
// a panel frame. Events are fault-only: they never change the panel's state or
// prevState, so state transitions still render through the panel refresh diff.
let deviceFaults = { PLC1: {}, PLC2: {} };
let deviceFaultsInitialized = false;

function handleFaultEvent(data) {
    const evt = data.PLC1 || data.PLC2;
    if (!evt) return;
    const key = evt.plc === 'PLC2' ? 'PLC2' : 'PLC1';
    seedDeviceFaults(key, (evt.data && evt.data.activeFaults) || {});
    if (plcData[key]) {
        plcData[key].data = Object.assign({}, plcData[key].data, evt.data);
    }
    updateEstopButton();
}

// handleRestart consumes the "restart" broadcast fired after the simulated
// PLCs reboot: every client resets its cached state and renders a fresh IDLE
// boot. The dashboard itself stays connected across the restart.
function handleRestart() {
    plcData = { PLC1: null, PLC2: null };
    prevState = { PLC1: '', PLC2: '' };
    prevIncompleteSig = '';
    lastCellData = null;
    deviceFaults = { PLC1: {}, PLC2: {} };
    deviceFaultsInitialized = false;
    autoFeedEnabled = false;
    renderDefaultScreens();
    renderAllDeviceFaults();
    updateEstopButton();
    updateAutoFeedToggle(false);
    showSystemStatus('RESTART SYSTEM — PLCs REBOOTED TO IDLE');
}

function seedDeviceFaults(plc, activeFaults) {
    deviceFaults[plc] = activeFaults;
    deviceFaultsInitialized = true;
    renderAllDeviceFaults();
}

function renderAllDeviceFaults() {
    renderDeviceFaults(Object.assign({}, deviceFaults.PLC1, deviceFaults.PLC2));
}

// --- Device Fault Panel ---
const deviceFaultCodes = {
    'Printer51': [{ code: 'F001', desc: 'Connection error' }, { code: 'F002', desc: 'Print issue' }, { code: 'F003', desc: 'No data' }, { code: 'F004', desc: 'No label' }, { code: 'F999', desc: 'Unknown fault' }],
    'Printer52': [{ code: 'F001', desc: 'Connection error' }, { code: 'F002', desc: 'Print issue' }, { code: 'F003', desc: 'No data' }, { code: 'F004', desc: 'No label' }, { code: 'F999', desc: 'Unknown fault' }],
    'Robot': [{ code: 'F101', desc: 'Connection error' }, { code: 'F102', desc: 'Pick failed' }, { code: 'F103', desc: 'Paste failed' }, { code: 'F999', desc: 'Unknown fault' }],
    'M2Scanner': [{ code: 'F201', desc: 'Connection error' }, { code: 'F202', desc: 'Scan failed' }, { code: 'F999', desc: 'Unknown fault' }],
    'IPC': [{ code: 'F301', desc: 'Connection error' }, { code: 'F302', desc: 'Data error' }, { code: 'F303', desc: 'Logic error' }, { code: 'F999', desc: 'Unknown fault' }],
    'PLCM1': [{ code: 'F401', desc: 'Connection error' }, { code: 'F999', desc: 'Unknown fault' }],
    'PLCM2': [{ code: 'F501', desc: 'Connection error' }, { code: 'F999', desc: 'Unknown fault' }]
};

function renderDeviceFaults(activeFaults) {
    var list = document.getElementById('device-fault-list');
    if (!list) return;

    var devices = ['Printer51', 'Printer52', 'Robot', 'M2Scanner', 'IPC', 'PLCM1', 'PLCM2'];

    // Full build on first render (including when the loading placeholder is
    // still present); targeted updates afterwards to preserve dropdown state
    // across 50ms WebSocket snapshots.
    if (list.children.length === 0 || list.querySelector('.device-loading')) {
        var html = '<div class="device-row header-row"><span>Device</span><span>State</span><span>Code</span><span>Description</span><span>Selector</span><span>Action</span></div>';
        devices.forEach(function (device) {
            var fault = activeFaults[device];
            var active = fault && fault.active;
            var codes = deviceFaultCodes[device] || [];
            var options = '<option value="">-- Select --</option>';
            codes.forEach(function (c) {
                options += '<option value="' + c.code + '">' + c.code + ' - ' + c.desc + '</option>';
            });
            html += '<div class="device-row" id="dev-row-' + device + '">' +
                '<span class="device-name">' + device + '</span>' +
                '<span class="' + (active ? 'fault' : 'ok') + '">' + (active ? 'FAULT' : 'OK') + '</span>' +
                '<span class="device-fault-code">' + (active ? fault.code : '\u2014') + '</span>' +
                '<span class="device-fault-desc">' + (active ? fault.description : '\u2014') + '</span>' +
                '<span><select id="dev-sel-' + device + '" onchange="onDeviceFaultSelect(\'' + device + '\')">' + options + '</select></span>' +
                '<span><button id="dev-btn-' + device + '" class="btn ' + (active ? 'btn-success' : 'btn-warning') + '" onclick="toggleDeviceFault(\'' + device + '\')"' + (active ? '' : ' disabled') + '>' + (active ? 'Clear' : 'Trigger') + '</button></span>' +
                '</div>';
        });
        list.innerHTML = html;
        return;
    }

    // Targeted in-place updates for each device row.
    devices.forEach(function (device) {
        var fault = activeFaults[device];
        var active = fault && fault.active;
        var row = document.getElementById('dev-row-' + device);
        if (!row) return;
        var cells = row.querySelectorAll('span');
        if (cells.length < 4) return;
        cells[1].textContent = active ? 'FAULT' : 'OK';
        cells[1].className = active ? 'fault' : 'ok';
        cells[2].textContent = active ? fault.code : '\u2014';
        cells[3].textContent = active ? fault.description : '\u2014';
        var btn = document.getElementById('dev-btn-' + device);
        if (btn) {
            var isClear = btn.textContent === 'Clear';
            if (active && !isClear) { btn.textContent = 'Clear'; btn.className = 'btn btn-success'; }
            else if (!active && isClear) { btn.textContent = 'Trigger'; btn.className = 'btn btn-warning'; }
        }
    });
}

function onDeviceFaultSelect(device) {
    var sel = document.getElementById('dev-sel-' + device);
    var btn = document.getElementById('dev-btn-' + device);
    if (!sel || !btn) return;
    btn.disabled = !sel.value;
}

function toggleDeviceFault(device) {
    var sel = document.getElementById('dev-sel-' + device);
    var btn = document.getElementById('dev-btn-' + device);
    if (!sel || !btn) return;
    var plcID = (device === 'M2Scanner' || device === 'PLCM2') ? 'PLC2' : 'PLC1';

    if (btn.textContent === 'Clear') {
        sendAction(plcID, 'clearFault', { device: device });
        btn.textContent = 'Trigger';
        btn.className = 'btn btn-warning';
        sel.disabled = false;
    } else {
        var code = sel.value;
        if (!code) { showStatus(plcID, 'Select a fault code first', 'error'); return; }
        sendAction(plcID, 'injectFault', { device: device, code: code });
        btn.textContent = 'Clear';
        btn.className = 'btn btn-success';
        sel.disabled = true;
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

    const logoutDisabled = state === 'RUNNING' || state === 'CYCLE_COMPLETED' || state === 'FAULTED';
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
                <div class="form-group"><label>OBD Code</label><input type="text" id="m1-obd" maxlength="50" placeholder="Enter OBD code"></div>
                <div style="margin-bottom:12px">
                    <div style="color:var(--mute);font-size:14px;margin-bottom:6px;font-weight:500">Workstation</div>
                    <div class="station-selector">
                        <button class="station-btn active" onclick="selectStation(this, '51')"><span class="station-num">51</span><span class="station-text">Big Label</span></button>
                        <button class="station-btn" onclick="selectStation(this, '52')"><span class="station-num">52</span><span class="station-text">Small Label</span></button>
                    </div>
                </div>
                <button class="btn btn-primary" onclick="m1SelectOBD()">Select OBD</button>`;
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
        case 'LINE_CLEARED': {
            m1Incomplete = Array.isArray(d.incompleteBatches) ? d.incompleteBatches : [];
            m1SelectedResume = d.selectedResumeBatch || null;
            if (!d.incompleteBatchesChecked) {
                main.innerHTML = `
                    <section class="selector-block">
                        <div class="selector-kicker">CHECKING</div>
                        <p class="selector-empty" style="margin:0">Checking for incomplete batches…</p>
                    </section>`;
                msg.innerHTML = 'Line cleared.';
            } else if (m1Incomplete.length === 0) {
                renderM1NewBatchForm();
                msg.innerHTML = 'Line cleared. Prepare a new batch.';
            } else {
                main.innerHTML = `
                    <section class="selector-block">
                        <button class="btn btn-secondary" onclick="renderM1NewBatchForm()">Process New Batch</button>
                    </section>
                    <section class="selector-block">
                        <div class="selector-select-row">
                            <input type="text" id="m1-resume-bcid" maxlength="50" placeholder="Batch #">
                            <button class="btn btn-primary" onclick="m1SelectResumeBatch()">Select</button>
                        </div>
                        <div class="selector-details" id="m1-resume-details">${m1ResumeDetailsHTML()}</div>
                        <button class="btn btn-primary" onclick="m1ResumeBatch()" ${m1SelectedResume ? '' : 'disabled'}>Prepare Print</button>
                    </section>`;
                msg.innerHTML = 'Line cleared. Select a batch to continue, or process a new batch.';
            }
            msg.className = 'panel-message info';
            break;
        }
        case 'PREPARED':
            main.innerHTML = `
                <h3 style="color: ${color}">READY TO RUN</h3>
                <button class="btn btn-success" onclick="startBothCycles()" style="min-height:108px;padding:20px;font-size:16px;line-height:1.4">Start Cycle</button>`;
            msg.innerHTML = 'Print prepared. Waiting to start cycle...';
            msg.className = 'panel-message info';
            break;
        case 'RUNNING':
            const cell = d.cell || {};
            const printerState = (cell.printer && cell.printer.state) || '--';
            const robotState = (cell.robot && cell.robot.state) || '--';
            const seqPrinted = d.labelsPrinted > 0 ? d.labelsPrinted : 0;
            const appliedCount = d.labelsApplied > 0 ? d.labelsApplied : 0;
            const faultText = d.faultType ? d.faultType.toUpperCase() : '';
            const faultBanner = d.fault
                ? `<div class="fault-banner">
                     FAULT: ${faultText} — label ${seqPrinted > 0 ? seqPrinted : 'current'} failed.
                     ${faultText === 'PICK' ? 'Remove any stuck label from the applicator, then reset.' : 'Check the printer, then reset to reprint the current label.'}
                     <button class="btn btn-warning" onclick="m1ResetError()">Reset Error</button>
                   </div>`
                : '';
            main.innerHTML = `
                <h3 style="color: ${color}">RUNNING CYCLE</h3>
                <div class="cell-strip">
                    <div class="cell-list">
                        <div class="cell-row"><span class="cell-label">PRINTER</span><span class="cell-value">${printerState}</span></div>
                        <div class="cell-row"><span class="cell-label">ROBOT</span><span class="cell-value">${robotState}</span></div>
                        <div class="cell-row"><span class="cell-label">PRINTED</span><span class="cell-value">${seqPrinted}</span></div>
                        <div class="cell-row"><span class="cell-label">APPLIED</span><span class="cell-value ok">${appliedCount}</span></div>
                    </div>
                </div>
                ${faultBanner}`;
            msg.innerHTML = '';
            msg.className = 'panel-message';
            break;
        case 'CYCLE_COMPLETED':
            main.innerHTML = `
                <h3 style="color: ${color}">CYCLE COMPLETED</h3>
                <div class="btn-stack">
                    <button class="btn btn-success" onclick="m1RunSameOBD()">Run with Same OBD</button>
                    <button class="btn btn-primary" onclick="m1RunNewOBD()">Run with New OBD</button>
                </div>`;
            msg.innerHTML = `Completed ${d.quantity || 0} labels.`;
            msg.className = 'panel-message success';
            break;
        case 'FAULTED':
            main.innerHTML = `
                <h3 style="color: ${color}">FAULTED — E-STOP</h3>
                <div class="batch-summary">
                    <div class="var-row"><span class="var-label">OBD</span><span class="var-value">${d.obd || '[TBC]'}</span></div>
                    <div class="var-row"><span class="var-label">BatchCard</span><span class="var-value">${d.bcid || '[TBC]'}</span></div>
                    <div class="var-row"><span class="var-label">QTY</span><span class="var-value">${d.quantity > 0 ? d.quantity : '[TBC]'}</span></div>
                    <div class="var-row"><span class="var-label">Status</span><span class="var-value">Halted — batch retained as incomplete</span></div>
                </div>
                <button class="btn btn-warning" onclick="restartSystem()">Restart System</button>`;
            msg.innerHTML = 'Cycle halted by E-Stop. Restart System to reboot both PLCs to IDLE.';
            msg.className = 'panel-message error';
            break;
    }

    applyPresetToM1();
}

function renderM1Variables(state, d) {
    const vars = document.getElementById('m1-vars');
    const rows = [
        { label: 'OBD', value: d.obd || '[TBC]' },
        { label: 'Workstation', value: d.workstation || '[TBC]' },
        { label: 'Material', value: d.mat || '[TBC]' },
        { label: 'Batch', value: d.lot || '[TBC]' },
        { label: 'QTY', value: d.quantity > 0 ? `${d.quantity}` : '[TBC]' }
    ];
    if (d.quantityOriginal > 0 && d.quantityOriginal !== d.quantity) {
        rows.push({ label: 'Original QTY', value: `${d.quantityOriginal}` });
    }
    rows.push(
        { label: 'BatchCard', value: d.bcid || '[TBC]' },
        { label: 'ClearID', value: d.clearID || '[TBC]' }
    );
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

    const logoutDisabled = state === 'RUNNING' || state === 'CYCLE_COMPLETED' || state === 'FAULTED';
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
            const passCount = d.labelsPassed > 0 ? d.labelsPassed : 0;
            const rejectCount = d.labelsRejected > 0 ? d.labelsRejected : 0;
            const scannedCount = d.labelsScanned > 0 ? d.labelsScanned : 0;
            main.innerHTML = `
                <h3 style="color: ${color}">RUNNING VERIFICATION</h3>
                <div class="cell-strip">
                    <div class="cell-list">
                        <div class="cell-row"><span class="cell-label">SCANNED</span><span class="cell-value">${scannedCount}</span></div>
                        <div class="cell-row"><span class="cell-label">PASSED</span><span class="cell-value ok">${passCount}</span></div>
                        <div class="cell-row"><span class="cell-label">REJECTED</span><span class="cell-value">${rejectCount}</span></div>
                    </div>
                </div>`;
            msg.innerHTML = '';
            msg.className = 'panel-message';
            break;
        case 'CYCLE_COMPLETED':
            const scanned = d.labelsScanned > 0 ? d.labelsScanned : 0;
            const passed = d.labelsPassed > 0 ? d.labelsPassed : 0;
            const rejected = d.labelsRejected > 0 ? d.labelsRejected : 0;
            main.innerHTML = `
                <h3 style="color: ${color}">CYCLE COMPLETED</h3>
                <div class="cell-strip">
                    <div class="cell-list">
                        <div class="cell-row"><span class="cell-label">SCANNED</span><span class="cell-value">${scanned}</span></div>
                        <div class="cell-row"><span class="cell-label">PASSED</span><span class="cell-value ok">${passed}</span></div>
                        <div class="cell-row"><span class="cell-label">REJECTED</span><span class="cell-value">${rejected}</span></div>
                    </div>
                </div>
                <div style="margin-top:12px">
                    <button class="btn btn-success" onclick="m2Acknowledge()">Acknowledge Completion</button>
                </div>`;
            msg.innerHTML = 'Verification cycle completed.';
            msg.className = 'panel-message success';
            break;
        case 'FAULTED':
            main.innerHTML = `
                <h3 style="color: ${color}">FAULTED — E-STOP</h3>
                <div class="batch-summary">
                    <div class="var-row"><span class="var-label">OBD</span><span class="var-value">${d.obd || '[TBC]'}</span></div>
                    <div class="var-row"><span class="var-label">BatchCard</span><span class="var-value">${d.bcid || '[TBC]'}</span></div>
                    <div class="var-row"><span class="var-label">Status</span><span class="var-value">Halted — awaiting Restart System</span></div>
                </div>
                <button class="btn btn-warning" onclick="restartSystem()">Restart System</button>`;
            msg.innerHTML = 'Verification halted by E-Stop.';
            msg.className = 'panel-message error';
            break;
    }

    applyPresetToM2();
}

function renderM2Variables(state, d) {
    const vars = document.getElementById('m2-vars');
    const rows = [
        { label: 'OBD', value: d.obd || '[TBC]' },
        { label: 'Workstation', value: d.workstation || '[TBC]' },
        { label: 'Material', value: d.mat || '[TBC]' },
        { label: 'Batch', value: d.lot || '[TBC]' },
        { label: 'QTY', value: d.quantity > 0 ? `${d.quantity}` : '[TBC]' },
        { label: 'BatchCard', value: d.bcid || '[TBC]' },
        { label: 'ClearID', value: d.clearID || '[TBC]' }
    ];
    vars.innerHTML = rows.map(i =>
        `<div class="var-row"><span class="var-label">${i.label}</span><span class="var-value ${i.value === '[TBC]' ? 'inactive' : 'active'}">${i.value}</span></div>`
    ).join('');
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

function restartSystem() {
    if (!confirm('Restart System?\n\nBoth PLC servers will reboot to IDLE. Operators must log in again and the batch will be discarded.')) return;
    sendAction('PLC1', 'resetSystem');
    showSystemStatus('RESTART SYSTEM');
}

function toggleEmergencyStop() {
    sendAction('PLC1', 'estop');
    showSystemStatus('E-STOP');
}

function updateEstopButton() {
    const active = plcData.PLC1 && plcData.PLC1.state === 'FAULTED';
    const button = document.getElementById('emergency-stop-btn');
    if (button) {
        button.classList.toggle('estop-active', !!active);
        button.setAttribute('aria-pressed', active ? 'true' : 'false');
    }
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

function m1ResumeDetailsHTML() {
    const b = m1SelectedResume;
    if (!b) return '<p class="selector-empty">Select a batch to load its details.</p>';
    return `
        <div class="selected-batch-id">${b.bcid}</div>
        <div class="batch-detail-grid">
            <div><span>Material</span><strong>${b.mat || '[TBC]'}</strong></div>
            <div><span>Lot</span><strong>${b.lot || '[TBC]'}</strong></div>
            <div><span>Total labels</span><strong>${b.total}</strong></div>
            <div><span>Printed</span><strong>${b.printed}</strong></div>
            <div><span>Applied</span><strong>${b.applied}</strong></div>
            <div><span>Verified</span><strong>${b.verified}</strong></div>
            <div><span>Remaining</span><strong>${b.remaining}</strong></div>
        </div>`;
}

function m1SelectResumeBatch() {
    const input = document.getElementById('m1-resume-bcid');
    const bcid = input && input.value.trim();
    if (!bcid) { showStatus('PLC1', 'Enter a batch card ID', 'error'); return; }
    sendAction('PLC1', 'selectResumeBatch', { bcid });
}

function m1ResumeBatch() {
    const bcid = m1SelectedResume && m1SelectedResume.bcid;
    if (!bcid) { showStatus('PLC1', 'Select a batch card first', 'error'); return; }
    sendAction('PLC1', 'resumeBatch', { bcid });
}

function renderM1NewBatchForm() {
    const main = document.getElementById('m1-main');
    const msg = document.getElementById('m1-message');
    if (!main) return;
    main.innerHTML = `
        <h3 style="color: ${stateColors.LINE_CLEARED}">PREPARE NEW BATCH</h3>
        <p style="color:var(--mute);font-size:11px;line-height:1.4;margin:0 0 12px">Enter the material, lot, and quantity for a new production batch.</p>
        <div class="form-group"><label>Material</label><input type="text" id="m1-mat" maxlength="50" placeholder="Enter material code"></div>
        <div class="form-group"><label>Batch</label><input type="text" id="m1-lot" maxlength="50" placeholder="Enter batch code"></div>
        <div class="form-group"><label>Quantity</label><input type="number" id="m1-qty" min="1" placeholder="Number of labels"></div>
        <button class="btn btn-primary" onclick="m1PreparePrint()">Prepare Print</button>`;
    if (msg) msg.innerHTML = 'Prepare a new batch for the selected OBD and workstation.';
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

function m1FeedBox() {
    sendAction('PLC1', 'feedBox');
}

function updateAutoFeedToggle(enabled) {
    autoFeedEnabled = enabled;
    const button = document.getElementById('auto-feed-toggle');
    if (!button) return;
    button.textContent = `AUTO FEED: ${enabled ? 'ON' : 'OFF'}`;
    button.classList.toggle('btn-success', enabled);
    button.classList.toggle('btn-primary', !enabled);
    button.setAttribute('aria-pressed', enabled ? 'true' : 'false');
    const feedBtn = document.getElementById('manual-feed-btn');
    if (feedBtn) feedBtn.disabled = enabled;
}

function toggleAutoFeed() {
    updateAutoFeedToggle(!autoFeedEnabled);
    sendAction('PLC1', 'setAutoFeed', { enabled: autoFeedEnabled });
}

function setupSpeedControls() {
    var feedSlider = document.getElementById('feed-speed');
    var printSlider = document.getElementById('print-speed');
    if (feedSlider) {
        feedSlider.addEventListener('input', function () {
            var ms = parseInt(this.value);
            document.getElementById('feed-speed-label').textContent = (ms / 1000).toFixed(1) + 's';
            sendAction('PLC1', 'setFeedSpeed', { ms: ms });
        });
    }
    if (printSlider) {
        printSlider.addEventListener('input', function () {
            var ms = parseInt(this.value);
            document.getElementById('print-speed-label').textContent = (ms / 1000).toFixed(1) + 's';
            sendAction('PLC1', 'setPrintSpeed', { ms: ms });
        });
    }
}

function updateSpeedControls(d) {
    if (!d) return;
    var feedSlider = document.getElementById('feed-speed');
    var feedLabel = document.getElementById('feed-speed-label');
    if (feedSlider && d.feedIntervalMs) {
        feedSlider.value = d.feedIntervalMs;
        if (feedLabel) feedLabel.textContent = (d.feedIntervalMs / 1000).toFixed(1) + 's';
    }
    var printSlider = document.getElementById('print-speed');
    var printLabel = document.getElementById('print-speed-label');
    if (printSlider && d.printSpeedMs) {
        printSlider.value = d.printSpeedMs;
        if (printLabel) printLabel.textContent = (d.printSpeedMs / 1000).toFixed(1) + 's';
    }
}

function m1ResetError() {
    sendAction('PLC1', 'resetError');
}

function m1PreparePrint() {
    const matEl = document.getElementById('m1-mat');
    if (!matEl) {
        // Resumed batch: values are already loaded engine-side.
        sendAction('PLC1', 'preparePrint', {});
        return;
    }
    const mat = matEl.value;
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

/* ---- Cell animation panel (live-synced canvas) ---- */
(function () {
    const canvas = document.getElementById('simCanvas');
    if (!canvas) return;
    const ctx = canvas.getContext('2d');
    const W = 800, H = 600;

    const BELT_Y = 300, BELT_H = 50;
    const BELT_TOP = BELT_Y - BELT_H / 2, BELT_BOT = BELT_Y + BELT_H / 2;
    const BELT_LEFT = 80, BELT_RIGHT = 720;
    const ROBOT_X = 250, ROBOT_Y = 365;
    const PRINTER_X = 285, PRINTER_Y = 225, LABEL_OFFSET_Y = 27;
    const SCANNER_X = 500, CHUTE_X = 620;
    const CHUTE_PASS_Y = 420, CHUTE_REJECT_Y = 180;
    const SORT_X = 620, SPAWN_X = 60;
    const ARM_LENGTH_1 = 80, ARM_LENGTH_2 = 70;
    const BOX_SIZE_PX = 32;
    const BELT_SPEED = 120;
    const BOX_COLORS = ['#e74c3c', '#3498db', '#2ecc71', '#f39c12', '#9b59b6', '#1abc9c', '#e67e22'];

    let cell = null;
    let boxes = [];
    let applyTimestamps = [];
    let lastAppliedCount = 0;
    let scara = { phase: 'idle', reach: 0.6, angle: 0.3, zDown: false, holdingLabel: false, trackX: ROBOT_X };
    let lastTick = performance.now();

    function el(id) { return document.getElementById(id); }

    function lerp(a, b, t) { return a + (b - a) * Math.min(1, Math.max(0, t)); }

    function reconcileBoxes(snapBoxes, now) {
        const byId = new Map(boxes.map(b => [b.id, b]));
        const kept = [];
        for (const sb of snapBoxes) {
            const existing = byId.get(sb.id);
            if (existing) {
                const position = Number(sb.position) || 0;
                const sampleSeconds = existing.lastSample ? (now - existing.lastSample) / 1000 : 0;
                if (sampleSeconds > 0.005 && sampleSeconds < 1) {
                    const observedVelocity = (position - existing.serverPosition) / sampleSeconds;
                    existing.velocity = lerp(existing.velocity, observedVelocity, 0.6);
                }
                existing.phase = sb.phase;
                existing.hasLabel = sb.hasLabel;
                existing.code = sb.code;
                existing.routed = sb.routed;
                existing.position = position;
                existing.serverPosition = position;
                existing.lastSample = now;
                kept.push(existing);
            } else {
                const position = Number(sb.position) || 0;
                kept.push({
                    id: sb.id,
                    x: SPAWN_X,
                    y: BELT_Y,
                    phase: sb.phase,
                    hasLabel: sb.hasLabel,
                    code: sb.code,
                    routed: sb.routed,
                    position,
                    renderPosition: position,
                    serverPosition: position,
                    velocity: 0,
                    lastSample: now,
                    color: BOX_COLORS[Math.abs(sb.id) % BOX_COLORS.length]
                });
            }
        }
        boxes = kept;
    }

    function advanceBoxes(dt) {
        for (const b of boxes) {
            // Extrapolate between server snapshots, then gently correct drift.
            b.renderPosition += b.velocity * dt;
            b.renderPosition = lerp(b.renderPosition, b.position, dt * 6);
            b.renderPosition = Math.max(0, Math.min(1, b.renderPosition));
            b.x = BELT_LEFT + (BELT_RIGHT - BELT_LEFT) * b.renderPosition;
            if (b.phase === 'sorting') {
                const ty = b.routed === 'reject' ? CHUTE_REJECT_Y : b.routed === 'pass' ? CHUTE_PASS_Y : BELT_Y;
                b.y = lerp(b.y, ty, dt * 3);
            } else {
                b.y = BELT_Y;
            }
        }
        boxes = boxes.filter(b => b.phase !== 'done');
    }

    function updateScara(dt) {
        if (!cell || !cell.robot) { scara.phase = 'idle'; return; }
        scara.phase = cell.robot.state || 'idle';
        scara.holdingLabel = !!cell.robot.holdingLabel;

        const st = scara.phase;
        const useBox = st === 'tracking' || st === 'pasting';
        const usePrint = st === 'picking';
        const useWait = st === 'waiting';

        let tx, ty;
        if (useBox) {
            const target = boxes.find(b => b.id === cell.robot.targetBoxID) || boxes.find(b => b.phase === 'in_position');
            tx = target ? target.x : scara.trackX;
            ty = BELT_Y;
        } else if (useWait) {
            tx = PRINTER_X; ty = BELT_Y;
        } else if (usePrint) {
            tx = PRINTER_X; ty = PRINTER_Y + LABEL_OFFSET_Y;
        } else {
            scara.angle = Math.atan2(PRINTER_X - ROBOT_X, ROBOT_Y - (PRINTER_Y + LABEL_OFFSET_Y));
            scara.reach = 0.28;
            scara.zDown = false;
            return;
        }

        scara.trackX = tx;
        const dx = tx - ROBOT_X, dy = ty - ROBOT_Y;
        const dist = Math.sqrt(dx * dx + dy * dy);
        const targetReach = Math.min(dist / (ARM_LENGTH_1 + ARM_LENGTH_2), 1);
        scara.reach = lerp(scara.reach, targetReach, dt * 3);
        scara.zDown = st === 'picking' || st === 'pasting';
    }

    function roundRect(ctx, x, y, w, h, r) {
        ctx.moveTo(x + r, y);
        ctx.lineTo(x + w - r, y);
        ctx.arcTo(x + w, y, x + w, y + r, r);
        ctx.lineTo(x + w, y + h - r);
        ctx.arcTo(x + w, y + h, x + w - r, y + h, r);
        ctx.lineTo(x + r, y + h);
        ctx.arcTo(x, y + h, x, y + h - r, r);
        ctx.lineTo(x, y + r);
        ctx.arcTo(x, y, x + r, y, r);
    }

    function drawFactoryFloor() {
        ctx.fillStyle = '#2d2d3d';
        ctx.fillRect(0, 0, W, H);
        ctx.fillStyle = '#33334415';
        for (let x = 0; x < W; x += 4) {
            for (let y = 0; y < H; y += 4) {
                if (((x * 7 + y * 13) % 17) < 5) ctx.fillRect(x, y, 2, 2);
            }
        }
        ctx.strokeStyle = '#33335518';
        ctx.lineWidth = 1;
        for (let x = 0; x < W; x += 40) { ctx.beginPath(); ctx.moveTo(x, 0); ctx.lineTo(x, H); ctx.stroke(); }
        for (let y = 0; y < H; y += 40) { ctx.beginPath(); ctx.moveTo(0, y); ctx.lineTo(W, y); ctx.stroke(); }
    }

    function drawConveyor(time) {
        ctx.save();
        ctx.fillStyle = '#3a3a4a';
        ctx.fillRect(BELT_LEFT, BELT_TOP, BELT_RIGHT - BELT_LEFT, BELT_H);
        const stripeW = 12;
        const moving = cell && cell.robot && cell.robot.state === 'tracking';
        const offset = moving ? (time * BELT_SPEED * 0.05) % stripeW : 0;
        ctx.fillStyle = '#4a4a5a';
        for (let x = BELT_LEFT + offset; x < BELT_RIGHT; x += stripeW * 2) ctx.fillRect(x, BELT_TOP + 2, stripeW, BELT_H - 4);
        ctx.strokeStyle = '#555566';
        ctx.lineWidth = 2;
        ctx.strokeRect(BELT_LEFT, BELT_TOP, BELT_RIGHT - BELT_LEFT, BELT_H);

        ctx.fillStyle = '#666677';
        const rollerAngle = moving ? time * BELT_SPEED * 0.1 : 0;
        for (const rx of [BELT_LEFT, BELT_RIGHT]) {
            ctx.save();
            ctx.translate(rx, BELT_Y);
            ctx.rotate(rollerAngle);
            ctx.beginPath(); ctx.arc(0, 0, 8, 0, Math.PI * 2); ctx.fill();
            ctx.strokeStyle = '#555566'; ctx.lineWidth = 1;
            ctx.beginPath(); ctx.moveTo(-5, 0); ctx.lineTo(5, 0); ctx.stroke();
            ctx.restore();
        }

        ctx.fillStyle = '#444455';
        for (const x of [-6, -3, 0, 3, 6].map(v => 300 + v * 50)) {
            if (x > BELT_LEFT && x < BELT_RIGHT) {
                ctx.fillRect(x - 3, BELT_TOP - 4, 6, BELT_H + 8);
                ctx.fillRect(x - 4, BELT_BOT + 4, 3, 12);
                ctx.fillRect(x + 1, BELT_BOT + 4, 3, 12);
            }
        }
        ctx.restore();
    }

    function drawFeeder(time) {
        ctx.save();
        ctx.fillStyle = '#3a3a5c';
        ctx.strokeStyle = '#4a4a6c';
        ctx.lineWidth = 2;
        ctx.beginPath(); roundRect(ctx, BELT_LEFT - 40, BELT_TOP - 15, 45, BELT_H + 30, 5); ctx.fill(); ctx.stroke();

        const hasBoxes = boxes.length > 0;
        const arrowX = BELT_LEFT - 15 + (hasBoxes ? Math.sin(time * 4) * 5 : 0);
        ctx.fillStyle = '#fbbf24';
        ctx.beginPath();
        ctx.moveTo(arrowX + 10, BELT_Y);
        ctx.lineTo(arrowX - 5, BELT_Y - 8);
        ctx.lineTo(arrowX - 5, BELT_Y + 8);
        ctx.closePath(); ctx.fill();

        ctx.fillStyle = '#ef4444';
        ctx.shadowColor = '#ef4444';
        ctx.shadowBlur = hasBoxes ? 6 : 2;
        ctx.beginPath(); ctx.arc(BELT_LEFT - 22, BELT_TOP - 8, 3, 0, Math.PI * 2); ctx.fill();
        ctx.shadowBlur = 0;
        ctx.restore();
    }

    function drawPrinter(time) {
        const pw = 60, ph = 35;
        const st = (cell && cell.printer && cell.printer.state) || 'idle';
        const isFault = !!(cell && cell.printer && cell.printer.fault);
        ctx.save();
        ctx.fillStyle = isFault ? '#3a2a2a' : '#e8e8f0';
        ctx.strokeStyle = isFault ? '#ef4444' : '#999999';
        ctx.lineWidth = isFault ? 2 : 1.5;
        ctx.beginPath(); roundRect(ctx, PRINTER_X - pw / 2, PRINTER_Y - ph / 2, pw, ph, 4); ctx.fill(); ctx.stroke();

        ctx.fillStyle = '#333344';
        ctx.font = 'bold 8px monospace';
        ctx.textAlign = 'center'; ctx.textBaseline = 'middle';
        ctx.fillText('PRINTER', PRINTER_X, PRINTER_Y - 4);

        const sc = isFault ? '#ef4444' : st === 'ready' ? '#22c55e' : st === 'printing' ? '#fbbf24' : st === 'plate_empty' ? '#ef4444' : '#666666';
        const stLabel = isFault ? 'FAULT' : st === 'ready' ? 'READY' : st === 'printing' ? 'PRINTING' : st === 'plate_empty' ? 'EMPTY' : 'IDLE';
        ctx.fillStyle = sc;
        ctx.shadowColor = sc;
        ctx.shadowBlur = (isFault || st === 'ready' || st === 'printing') ? 6 : 0;
        ctx.beginPath(); ctx.arc(PRINTER_X + pw / 2 - 7, PRINTER_Y + ph / 2 - 7, 3, 0, Math.PI * 2); ctx.fill();
        ctx.shadowBlur = 0;

        ctx.font = '6px monospace';
        ctx.textAlign = 'right';
        ctx.fillText(stLabel, PRINTER_X + pw / 2 - 2, PRINTER_Y + ph / 2 - 2);

        if (st === 'ready') {
            ctx.fillStyle = '#f0f0e0';
            ctx.strokeStyle = '#aaaaaa';
            ctx.lineWidth = 0.5;
            ctx.fillRect(PRINTER_X - 7, PRINTER_Y + ph / 2 + 4, 14, 10);
            ctx.strokeRect(PRINTER_X - 7, PRINTER_Y + ph / 2 + 4, 14, 10);
        }
        if (st === 'printing') {
            const pulse = 0.5 + 0.5 * Math.sin(time * 8);
            ctx.fillStyle = `rgba(251, 191, 36, ${0.2 + pulse * 0.2})`;
            ctx.fillRect(PRINTER_X - pw / 2, PRINTER_Y + ph / 2 + 2, pw, 3);
        }
        ctx.restore();
    }

    function drawBox(box) {
        const s = 32, hs = s / 2;
        ctx.save();
        ctx.translate(box.x, box.y);

        ctx.shadowColor = '#00000066';
        ctx.shadowBlur = 4;
        ctx.shadowOffsetY = 2;

        ctx.fillStyle = box.color;
        ctx.strokeStyle = '#00000044';
        ctx.lineWidth = 1.5;
        ctx.beginPath(); roundRect(ctx, -hs, -hs, s, s, 3); ctx.fill(); ctx.stroke();

        ctx.shadowColor = 'transparent'; ctx.shadowBlur = 0; ctx.shadowOffsetY = 0;

        ctx.fillStyle = '#f5f5dc88';
        ctx.fillRect(-hs + 3, -hs + 3, s - 6, s - 6);

        if (box.hasLabel) {
            ctx.fillStyle = '#ffffffdd';
            ctx.strokeStyle = '#33333366';
            ctx.lineWidth = 0.8;
            ctx.fillRect(-11, -7, 22, 10);
            ctx.strokeRect(-11, -7, 22, 10);
            ctx.fillStyle = '#999999';
            ctx.font = '5px sans-serif';
            ctx.textAlign = 'center'; ctx.textBaseline = 'middle';
            ctx.fillText('L', 0, -2);
        }

        const isTracked = cell && cell.robot && cell.robot.targetBoxID === box.id;
        if (isTracked) {
            const pulse = 0.4 + 0.3 * Math.sin(Date.now() * 0.008);
            ctx.strokeStyle = `rgba(34, 197, 94, ${pulse})`;
            ctx.lineWidth = 2;
            ctx.setLineDash([4, 3]);
            ctx.strokeRect(-hs - 3, -hs - 3, s + 6, s + 6);
            ctx.setLineDash([]);
        }

        ctx.restore();
    }

    function drawScaraArm() {
        const baseX = ROBOT_X, baseY = ROBOT_Y;
        ctx.save();

        ctx.fillStyle = '#555566';
        ctx.strokeStyle = '#444455';
        ctx.lineWidth = 2;
        ctx.beginPath(); ctx.arc(baseX, baseY, 18, 0, Math.PI * 2); ctx.fill(); ctx.stroke();
        ctx.fillStyle = '#f59e0b';
        ctx.beginPath(); ctx.arc(baseX, baseY, 12, 0, Math.PI * 2); ctx.fill();

        const useBox = scara.phase === 'tracking' || scara.phase === 'pasting';
        const usePrint = scara.phase === 'picking';
        const useWait = scara.phase === 'waiting';
        const isDir = (useBox || usePrint || useWait) && scara.reach > 0.01;

        let j1x, j1y, endX, endY;

        if (isDir) {
            let tx, ty;
            if (useBox) { tx = scara.trackX; ty = BELT_Y; }
            else if (useWait) { tx = PRINTER_X; ty = BELT_Y; }
            else { tx = PRINTER_X; ty = PRINTER_Y + LABEL_OFFSET_Y; }

            const dx = tx - baseX, dy = ty - baseY;
            const dist = Math.sqrt(dx * dx + dy * dy);
            if (dist > 0) {
                const nx = dx / dist, ny = dy / dist;
                const totalLen = (ARM_LENGTH_1 + ARM_LENGTH_2) * scara.reach;
                const ratio = ARM_LENGTH_1 / (ARM_LENGTH_1 + ARM_LENGTH_2);
                const elbowBend = useBox && scara.reach > 0.5 ? 8 : 0;
                j1x = baseX + nx * totalLen * ratio - ny * elbowBend;
                j1y = baseY + ny * totalLen * ratio + nx * elbowBend;
                endX = baseX + nx * totalLen;
                endY = baseY + ny * totalLen;
            } else {
                j1x = baseX; j1y = baseY - ARM_LENGTH_1 * scara.reach;
                endX = baseX; endY = baseY - (ARM_LENGTH_1 + ARM_LENGTH_2) * scara.reach;
            }
        } else {
            const a = scara.angle, r = scara.reach;
            j1x = baseX + Math.sin(a) * ARM_LENGTH_1 * r;
            j1y = baseY - Math.cos(a) * ARM_LENGTH_1 * r;
            endX = j1x + Math.sin(a) * ARM_LENGTH_2 * r;
            endY = j1y - Math.cos(a) * ARM_LENGTH_2 * r;
        }

        ctx.shadowColor = '#00000055'; ctx.shadowBlur = 6; ctx.shadowOffsetY = 2;
        ctx.strokeStyle = '#7a8599'; ctx.lineWidth = 8; ctx.lineCap = 'round';
        ctx.beginPath(); ctx.moveTo(baseX, baseY); ctx.lineTo(j1x, j1y); ctx.stroke();
        ctx.shadowColor = 'transparent'; ctx.shadowBlur = 0; ctx.shadowOffsetY = 0;

        ctx.fillStyle = '#f59e0b';
        ctx.beginPath(); ctx.arc(j1x, j1y, 5, 0, Math.PI * 2); ctx.fill();
        ctx.fillStyle = '#c5841a';
        ctx.beginPath(); ctx.arc(j1x, j1y, 2.5, 0, Math.PI * 2); ctx.fill();

        ctx.shadowColor = '#00000044'; ctx.shadowBlur = 4; ctx.shadowOffsetY = 1;
        ctx.strokeStyle = '#6a7589'; ctx.lineWidth = 6;
        ctx.beginPath(); ctx.moveTo(j1x, j1y); ctx.lineTo(endX, endY); ctx.stroke();
        ctx.shadowColor = 'transparent'; ctx.shadowBlur = 0; ctx.shadowOffsetY = 0;

        const gSize = scara.holdingLabel ? 4 : 6;
        ctx.fillStyle = scara.holdingLabel ? '#f5f5dc' : '#444455';
        ctx.beginPath(); ctx.arc(endX, endY, gSize, 0, Math.PI * 2); ctx.fill();

        if (scara.zDown) {
            ctx.strokeStyle = '#ff660066'; ctx.lineWidth = 1; ctx.setLineDash([3, 3]);
            ctx.beginPath();
            ctx.moveTo(endX - 4, endY - 4); ctx.lineTo(endX + 4, endY + 4);
            ctx.moveTo(endX + 4, endY - 4); ctx.lineTo(endX - 4, endY + 4);
            ctx.stroke(); ctx.setLineDash([]);
        }

        if (useBox && cell && cell.robot && cell.robot.targetBoxID) {
            ctx.strokeStyle = '#22c55e33'; ctx.lineWidth = 1; ctx.setLineDash([2, 4]);
            ctx.beginPath(); ctx.moveTo(endX, endY); ctx.lineTo(scara.trackX, BELT_Y); ctx.stroke();
            ctx.setLineDash([]);
        }

        ctx.restore();
    }

    function computeEndEffector() {
        const baseX = ROBOT_X, baseY = ROBOT_Y;
        const useBox = scara.phase === 'tracking' || scara.phase === 'pasting';
        const usePrint = scara.phase === 'picking';
        const useWait = scara.phase === 'waiting';
        const isDir = (useBox || usePrint || useWait) && scara.reach > 0.01;

        if (isDir) {
            let tx, ty;
            if (useBox) { tx = scara.trackX; ty = BELT_Y; }
            else if (useWait) { tx = PRINTER_X; ty = BELT_Y; }
            else { tx = PRINTER_X; ty = PRINTER_Y + LABEL_OFFSET_Y; }
            const dx = tx - baseX, dy = ty - baseY;
            const dist = Math.sqrt(dx * dx + dy * dy);
            if (dist > 0) {
                const nx = dx / dist, ny = dy / dist;
                const totalLen = (ARM_LENGTH_1 + ARM_LENGTH_2) * scara.reach;
                return { x: Math.round(baseX + nx * totalLen), y: Math.round(baseY + ny * totalLen) };
            }
        }

        const a = scara.angle, r = scara.reach;
        const j1x = baseX + Math.sin(a) * ARM_LENGTH_1 * r;
        const j1y = baseY - Math.cos(a) * ARM_LENGTH_1 * r;
        return { x: Math.round(j1x + Math.sin(a) * ARM_LENGTH_2 * r), y: Math.round(j1y - Math.cos(a) * ARM_LENGTH_2 * r) };
    }

    function drawScanner(time) {
        ctx.save();
        ctx.fillStyle = '#444455';
        ctx.fillRect(SCANNER_X - 8, BELT_TOP - 20, 16, 20);
        ctx.fillRect(SCANNER_X - 8, BELT_BOT, 16, 20);
        ctx.fillStyle = '#333344';
        ctx.fillRect(SCANNER_X - 15, BELT_TOP - 22, 30, 6);
        ctx.fillRect(SCANNER_X - 15, BELT_BOT + 16, 30, 6);

        const isScanning = boxes.some(b => b.phase === 'sorting' && Math.abs(b.x - SCANNER_X) < 40)
            || (cell && cell.scanner && cell.scanner.readOK);
        const laserColor = isScanning ? '#ff3333' : '#660000';
        const alpha = isScanning ? 0.7 : 0.2;
        const sweepOffset = isScanning ? Math.sin(time * 3) * 8 : 0;
        ctx.strokeStyle = laserColor;
        ctx.globalAlpha = alpha;
        ctx.lineWidth = isScanning ? 3 : 2;
        ctx.beginPath();
        ctx.moveTo(SCANNER_X + sweepOffset, BELT_TOP + 2);
        ctx.lineTo(SCANNER_X - sweepOffset, BELT_BOT - 2);
        ctx.stroke();
        ctx.globalAlpha = 1;

        const ic = isScanning ? '#ef4444' : '#22c55e';
        ctx.fillStyle = ic;
        ctx.shadowColor = ic;
        ctx.shadowBlur = isScanning ? 8 : 3;
        ctx.beginPath(); ctx.arc(SCANNER_X, BELT_TOP - 28, 4, 0, Math.PI * 2); ctx.fill();
        ctx.shadowBlur = 0;
        ctx.restore();
    }

    function drawChute(x, y, color, label, angle) {
        ctx.save();
        ctx.translate(x, y);
        ctx.rotate(angle);
        ctx.fillStyle = '#666677';
        ctx.strokeStyle = '#555566';
        ctx.lineWidth = 1.5;
        ctx.beginPath(); roundRect(ctx, -40, -12, 80, 24, 3); ctx.fill(); ctx.stroke();
        ctx.fillStyle = '#555566';
        ctx.fillRect(-40, -14, 3, 28); ctx.fillRect(37, -14, 3, 28);
        ctx.fillStyle = color;
        ctx.shadowColor = color; ctx.shadowBlur = 6;
        ctx.beginPath(); ctx.arc(30, 0, 4, 0, Math.PI * 2); ctx.fill(); ctx.shadowBlur = 0;
        ctx.fillStyle = '#ffffff';
        ctx.font = 'bold 8px sans-serif';
        ctx.textAlign = 'center'; ctx.textBaseline = 'middle';
        ctx.fillText(label, 0, 0);
        ctx.restore();
    }

    function drawTitle() {
        ctx.save();
        ctx.fillStyle = '#ffffffaa';
        ctx.font = 'bold 14px monospace';
        ctx.textAlign = 'left'; ctx.textBaseline = 'top';
        
        ctx.fillStyle = '#ffffff99';
        ctx.font = '10px monospace';
        ctx.fillText('INPUT →', 10, BELT_Y - 6);
        ctx.fillText('→ OUTPUT', BELT_RIGHT + 5, BELT_Y - 6);
        ctx.fillStyle = '#ffffff77';
        ctx.font = '9px monospace';
        ctx.textAlign = 'center';
        ctx.fillText('SCARA ARM', ROBOT_X, ROBOT_Y + 30);
        ctx.fillText('SCANNER', SCANNER_X, BELT_BOT + 42);
        ctx.fillText('PASS', CHUTE_X, CHUTE_PASS_Y + 28);
        ctx.fillText('REJECT', CHUTE_X, CHUTE_REJECT_Y - 28);
        ctx.restore();
    }

    function drawFeedLines() {
        ctx.strokeStyle = '#ffffff08';
        ctx.lineWidth = 1;
        ctx.setLineDash([2, 6]);
        ctx.beginPath(); ctx.moveTo(PRINTER_X, PRINTER_Y + 18); ctx.lineTo(ROBOT_X, ROBOT_Y - 18); ctx.stroke();
        ctx.setLineDash([]);
    }

    function drawDashedConnections() {
        ctx.strokeStyle = '#22c55e33';
        ctx.lineWidth = 1;
        ctx.setLineDash([4, 4]);
        ctx.beginPath(); ctx.moveTo(BELT_RIGHT, BELT_Y); ctx.lineTo(CHUTE_X - 20, CHUTE_PASS_Y); ctx.stroke();
        ctx.strokeStyle = '#ef444433';
        ctx.beginPath(); ctx.moveTo(BELT_RIGHT, BELT_Y); ctx.lineTo(CHUTE_X - 20, CHUTE_REJECT_Y); ctx.stroke();
        ctx.setLineDash([]);
    }

    function draw(time) {
        ctx.clearRect(0, 0, W, H);
        drawFactoryFloor();
        drawConveyor(time);
        drawPrinter(time);
        drawFeedLines();
        drawFeeder(time);
        for (const box of boxes) drawBox(box);
        drawScaraArm();
        drawScanner(time);
        drawChute(CHUTE_X + 20, CHUTE_PASS_Y, '#22c55e', 'PASS', Math.atan2(CHUTE_PASS_Y - BELT_Y, CHUTE_X - BELT_RIGHT));
        drawChute(CHUTE_X + 20, CHUTE_REJECT_Y, '#ef4444', 'REJECT', Math.atan2(CHUTE_REJECT_Y - BELT_Y, CHUTE_X - BELT_RIGHT));
        drawDashedConnections();
        drawTitle();
    }

    function updateAnimStats() {
        const c = cell || {};
        var p = plcData.PLC1 && plcData.PLC1.data;
        const boxesIn = el('anim-boxesin');
        if (boxesIn) boxesIn.textContent = c.boxesIn > 0 ? c.boxesIn : 0;
        const rejected = el('anim-rejected');
        if (rejected) rejected.textContent = c.labelsRejected > 0 ? c.labelsRejected : 0;
        const scannedCode = el('anim-scanned-code');
        if (scannedCode) scannedCode.textContent = c.lastScannedCode || '--';

        const applied = c.labelsApplied || 0;
        if (applied < lastAppliedCount) {
            applyTimestamps = [];
            lastAppliedCount = applied;
        }
        if (applied > lastAppliedCount) {
            applyTimestamps.push(performance.now());
            if (applyTimestamps.length > 10) applyTimestamps.shift();
            lastAppliedCount = applied;
        }
        const ppmEl = el('metrics-ppm');
        if (ppmEl) {
            var ppm = 0;
            if (applyTimestamps.length >= 2) {
                var recent = applyTimestamps.slice(-2);
                var elapsedMs = recent[1] - recent[0];
                ppm = Math.round((1 / elapsedMs) * 60000);
            }
            ppmEl.textContent = ppm;
            ppmEl.style.color = ppm > 0 ? 'var(--success)' : 'var(--ink)';
        }
        const cycleTimeEl = el('metrics-cycle-time');
        if (cycleTimeEl) {
            var ms = (p && p.elapsedTimeMs) || 0;
            cycleTimeEl.textContent = ms > 0 ? (ms / 1000).toFixed(1) + 's' : '--';
        }
        const printedAppliedEl = el('metrics-printed-applied');
        if (printedAppliedEl) {
            var printed = (p && p.labelsPrinted) || 0;
            var app = c.labelsApplied || 0;
            printedAppliedEl.textContent = printed + ' / ' + app;
        }

        const rsState = el('rs-state');
        if (rsState) {
            const st = (c.robot && c.robot.state) || 'idle';
            rsState.textContent = st.toUpperCase();
            rsState.className = (st === 'pasting' || st === 'tracking') ? 'val-green' : 'val-amber';
        }
        const rsLabel = el('rs-label');
        if (rsLabel) {
            const hold = !!(c.robot && c.robot.holdingLabel);
            rsLabel.textContent = hold ? 'YES' : 'NO';
            rsLabel.className = hold ? 'val-green' : 'val-gray';
        }
        const rsGripper = el('rs-gripper');
        if (rsGripper) {
            const ee = computeEndEffector();
            rsGripper.textContent = `(${ee.x}, ${ee.y})`;
        }
    }

    function frame(now) {
        const dt = Math.min((now - lastTick) / 1000, 0.05);
        lastTick = now;
        if (cell) {
            reconcileBoxes(cell.boxes || [], now);
            advanceBoxes(dt);
        }
        updateScara(dt);
        draw(now / 1000);
        updateAnimStats();
        requestAnimationFrame(frame);
    }

    window.setAnimCell = function (cellData) { cell = cellData; };
    requestAnimationFrame(frame);
})();
