(function () {
    'use strict';

    const batchList = document.getElementById('batch-list');
    const batchCount = document.getElementById('batch-count');
    const loginError = document.getElementById('loginError');
    const batchesTab = document.querySelector('.tab[data-tab="batches"]');
    const batchesContent = document.getElementById('tab-batches');
    const auditTab = document.querySelector('.tab[data-tab="audit"]');
    const auditContent = document.getElementById('tab-audit');
    let loggedInUser = '';
    let csrfToken = '';
    let auditBefore = 0;
    let auditHasMore = false;
    let auditLoaded = 0;
    let currentTab = 'landing';
    let batchRefreshSec = 5;
    let batchTimer = null;
    let statusTimer = null;
    const expandedBatches = {};

    function formatTs(ts) {
        if (!ts) return '';
        var s = String(ts).replace('T', ' ');
        if (s.length > 19) s = s.slice(0, 19);
        return s;
    }

    // --- Dashboard authentication ---
    function setAuthenticated(authenticated) {
        if (batchesTab) batchesTab.style.display = authenticated ? '' : 'none';
        if (batchesContent) batchesContent.style.display = authenticated ? '' : 'none';
        if (auditTab) auditTab.style.display = authenticated ? '' : 'none';
        if (auditContent) auditContent.style.display = authenticated ? '' : 'none';
        if (!authenticated) {
            if (batchTimer) { clearInterval(batchTimer); batchTimer = null; }
            if (currentTab !== 'landing') switchTab('landing');
        }
    }

    function bindLogin() {
        var button = document.getElementById('loginBtn');
        if (!button) return;
        button.addEventListener('click', function () {
            var user = document.getElementById('loginUser').value.trim();
            var pass = document.getElementById('loginPass').value;
            if (!user || !pass) { loginError.textContent = 'Enter username and password'; return; }
            loginError.textContent = '';
            fetch('/api/auth/login', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ USER: user, PSWD: pass })
            }).then(function (r) { return r.json(); }).then(function (data) {
                if (data.success === true) {
                    return loadCurrentUser();
                }
                loginError.textContent = data.message || 'Login failed';
            }).catch(function () {
                loginError.textContent = 'Connection error';
            });
        });
    }

    function loadCurrentUser() {
        return fetch('/api/auth/me').then(function (r) {
            if (!r.ok) throw new Error('not authenticated');
            return r.json();
        }).then(function (data) {
            loggedInUser = data.operator || '';
            csrfToken = data.csrf_token || '';
            renderLoggedIn();
            setAuthenticated(true);
            ensureBatchPolling();
        });
    }

    function renderLoggedIn() {
        document.getElementById('loginBar').innerHTML =
            '<span class="logged-in">Logged in as <strong></strong></span>' +
            '<button class="logout-btn" id="logoutBtn">Logout</button>';
        document.querySelector('#loginBar strong').textContent = loggedInUser;
        document.getElementById('logoutBtn').addEventListener('click', function () {
            fetch('/api/auth/logout', {
                method: 'POST',
                headers: { 'X-CSRF-Token': csrfToken }
            }).finally(function () { location.reload(); });
        });
    }

    // --- Tabs ---
    function switchTab(name) {
        document.querySelectorAll('.tab-content').forEach(function (c) { c.classList.remove('active'); });
        document.getElementById('tab-' + name).classList.add('active');
        document.querySelectorAll('.tab').forEach(function (t) { t.classList.remove('active'); });
        document.querySelector('.tab[data-tab="' + name + '"]').classList.add('active');
        currentTab = name;
        if (name === 'batches' && loggedInUser) loadBatches();
        if (name === 'audit' && loggedInUser) loadAudit(false);
    }

    // --- Landing status ---
    function setStatusItem(elId, on, text) {
        var el = document.getElementById(elId);
        if (!el) return;
        var dot = el.querySelector('.status-dot');
        if (dot) dot.setAttribute('data-state', on ? 'on' : 'off');
        var value = el.querySelector('.status-value');
        if (value) value.textContent = text;
    }

    function loadStatus() {
        fetch('/api/status').then(function (r) { return r.json(); }).then(function (data) {
            var running = data.status === 'running';
            var stateText = running ? 'Running' : (data.status === 'starting' ? 'Starting' : (data.status || 'Unknown'));
            setStatusItem('status-server', running, stateText);
            var sec = parseInt(data.batch_refresh_sec, 10);
            if (sec > 0 && sec !== batchRefreshSec) { batchRefreshSec = sec; ensureBatchPolling(); }
            (data.plcs || []).forEach(function (p) {
                if (p.id === 'plc.M1') setStatusItem('status-m1', p.connected, p.connected ? 'Connected · ' + p.name : 'Disconnected');
                if (p.id === 'plc.M2') setStatusItem('status-m2', p.connected, p.connected ? 'Connected · ' + p.name : 'Disconnected');
            });
        }).catch(function () {
            setStatusItem('status-server', false, 'Unreachable');
        });
    }

    function ensureBatchPolling() {
        if (batchTimer) clearInterval(batchTimer);
        batchTimer = setInterval(function () {
            if (loggedInUser && currentTab === 'batches') loadBatches();
        }, batchRefreshSec * 1000);
    }

    document.querySelectorAll('.tab:not(.disabled)').forEach(function (tab) {
        tab.addEventListener('click', function () { switchTab(this.getAttribute('data-tab')); });
    });

    // --- Batches ---
    function escapeHtml(value) {
        return String(value == null ? '' : value)
            .replace(/&/g, '&amp;')
            .replace(/</g, '&lt;')
            .replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;')
            .replace(/'/g, '&#039;');
    }

    function loadBatches() {
        fetch('/api/batches')
            .then(function (r) {
                if (r.status === 401) throw new Error('not authenticated');
                return r.json();
            })
            .then(renderBatches)
            .catch(function () {
                batchList.innerHTML = '<div class="batches-error">Failed to load batches</div>';
                batchCount.textContent = '';
            });
    }

    function renderBatches(data) {
        var batches = data.batches || [];
        batchCount.textContent = batches.length ? batches.length + ' found' : '';
        if (!batches.length) {
            batchList.innerHTML = '<div class="batches-empty">No downloaded batches</div>';
            return;
        }
        var html = '<table class="batches-table"><thead><tr>' +
            '<th></th><th>OBD</th><th>BCID</th><th>MAT</th><th>LOT</th>' +
            '<th>QTY</th><th>Files</th><th>Printed</th><th>Applied</th><th>Verified</th><th>Status</th><th style="width:120px">Close</th></tr></thead><tbody>';
        batches.forEach(function (batch) {
            var verified = batch.labels_verified + '/' + batch.labels_total;
            var complete = batch.labels_total > 0 && batch.labels_verified >= batch.labels_total;
            var status = complete ? '<span class="badge-complete">Verified</span>' :
                '<span class="badge-progress">In Progress</span>';
            var disabled = batch.labels_verified === 0 ? ' disabled' : '';
            var key = batch.obd + '|' + batch.bcid;
            html += '<tr>' +
                '<td><button class="batch-expand-btn" data-key="' + escapeHtml(key) + '" data-obd="' + escapeHtml(batch.obd) + '" data-bcid="' + escapeHtml(batch.bcid) + '">' + (expandedBatches[key] ? '-' : '+') + '</button></td>' +
                '<td>' + escapeHtml(batch.obd) + '</td>' +
                '<td class="bcid">' + escapeHtml(batch.bcid) + '</td>' +
                '<td>' + escapeHtml(batch.mat) + '</td>' +
                '<td>' + escapeHtml(batch.lot) + '</td>' +
                '<td>' + escapeHtml(batch.quantity) + '</td>' +
                '<td>' + escapeHtml(batch.downloaded_files) + '</td>' +
                '<td class="num">' + escapeHtml(batch.labels_printed) + '</td>' +
                '<td class="num">' + escapeHtml(batch.labels_applied != null ? batch.labels_applied : 0) + '</td>' +
                '<td class="num">' + escapeHtml(verified) + '</td>' +
                '<td>' + status + '</td>' +
                '<td><button class="batch-complete-btn' + disabled + '" onclick="completeBatch(\'' + escapeHtml(batch.obd) + '\',\'' + escapeHtml(batch.bcid) + '\',this)"' + disabled + '>Confirm &amp; Close</button></td>' +
                '</tr>';
        });
        html += '</tbody></table>';
        batchList.innerHTML = html;
        batchList.querySelectorAll('.batch-expand-btn').forEach(function (button) {
            button.addEventListener('click', function () {
                toggleBatchDetail(button);
            });
            if (expandedBatches[button.dataset.key]) loadBatchDetail(button);
        });
    }

    function completeBatch(obd, bcid, btn) {
        btn.disabled = true;
        btn.textContent = '...';
        fetch('/ipc/IPCCompleteBatch', {
            method: 'POST',
            body: JSON.stringify({ OBD: obd, BCID: bcid }),
            headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken }
        }).then(function (r) { return r.json(); }).then(function (data) {
            if (data.success) {
                loadBatches();
            } else {
                btn.disabled = false;
                btn.textContent = 'Confirm & Close';
                showConfirmDialog(data);
            }
        }).catch(function () {
            btn.disabled = false;
            btn.textContent = 'Confirm & Close';
            showConfirmDialog({ message: 'Network error, try again' });
        });
    }

    function showConfirmDialog(data) {
        var overlay = document.getElementById('confirm-dialog-overlay');
        if (!overlay) {
            overlay = document.createElement('div');
            overlay.id = 'confirm-dialog-overlay';
            overlay.style.cssText = 'position:fixed;inset:0;background:rgba(0,0,0,0.5);z-index:1000;display:flex;align-items:center;justify-content:center';
            document.body.appendChild(overlay);
            overlay.addEventListener('click', function (e) {
                if (e.target === overlay) overlay.remove();
            });
        }
        var message = data.message || 'sync failed';
        var detailsHtml = '';
        var sr = data.server_response;
        if (sr) {
            var lines = [];
            for (var key in sr) {
                if (key === 'success' || key === 'message') continue;
                lines.push('<div style="margin:2px 0"><strong>' + key + ':</strong> ' + JSON.stringify(sr[key], null, 2) + '</div>');
            }
            if (lines.length) detailsHtml = lines.join('');
        }
        var box = document.createElement('div');
        box.style.cssText = 'background:#fff;border-radius:14px;padding:24px;max-width:520px;width:90%;box-shadow:rgba(0,0,0,0.02) 0 0 0 1px, rgba(0,0,0,0.04) 0 2px 6px, rgba(0,0,0,0.1) 0 4px 8px;font-family:\'Airbnb Cereal VF\',Circular,-apple-system,system-ui,Roboto,sans-serif;font-size:13px;line-height:1.5';
        box.innerHTML = '<div style="font-size:16px;font-weight:600;margin-bottom:8px;color:#c13515">&#10006; Confirm &amp; Close Failed</div>' +
            '<div style="margin-bottom:10px;color:#222222">' + escapeHtml(message) + '</div>' +
            (detailsHtml ? '<div style="border-top:1px solid #ebebeb;padding-top:8px;margin-top:8px;color:#3f3f3f">' + detailsHtml + '</div>' : '') +
            '<button onclick="this.closest(\'#confirm-dialog-overlay\').remove()" style="margin-top:16px;background:#ff385c;border:none;color:#fff;padding:10px 20px;font-family:\'Airbnb Cereal VF\',Circular,sans-serif;font-size:14px;font-weight:500;border-radius:8px;cursor:pointer">OK</button>';
        overlay.innerHTML = '';
        overlay.appendChild(box);
    }

    function loadBatchDetail(button) {
        var row = button.closest('tr');
        fetch('/api/batches/detail?obd=' + encodeURIComponent(button.dataset.obd) + '&bcid=' + encodeURIComponent(button.dataset.bcid))
            .then(function (r) { return r.json(); })
            .then(function (data) {
                if (!row.isConnected) return;
                var next = row.nextElementSibling;
                if (next && next.classList.contains('batch-detail-row')) next.remove();
                row.insertAdjacentHTML('afterend', detailRowsHtml(data.details || []));
            })
            .catch(function () {});
    }

    function detailRowsHtml(details) {
        var html = '<tr class="batch-detail-row"><td colspan="12"><table class="batch-detail-table">' +
            '<thead><tr><th>Seq</th><th>BC2D</th><th>Prints</th><th>Print Times</th><th>Applied</th><th>Applied At</th><th>Verified</th><th>Verified At</th></tr></thead><tbody>';
        details.forEach(function (detail) {
            var printTimes = (detail.print_timestamps || []).map(function (ts) { return formatTs(ts); }).join(', ');
            var appliedAt = (detail.applied_at || []).map(function (ts) { return formatTs(ts); }).join(', ');
            html += '<tr><td>' + escapeHtml(detail.seq) + '</td><td>' + escapeHtml(detail.label_code) + '</td>' +
                '<td>' + escapeHtml(detail.prints) + '</td>' +
                '<td style="font-size:11px;color:#666">' + escapeHtml(printTimes || '---') + '</td>' +
                '<td>' + escapeHtml(detail.applied) + '</td>' +
                '<td style="font-size:11px;color:#666">' + escapeHtml(appliedAt || '---') + '</td>' +
                '<td>' + (detail.verified ? '<span class="badge-complete">Yes</span>' : '<span class="badge-progress">No</span>') + '</td>' +
                '<td>' + escapeHtml(formatTs(detail.verified_at) || '---') + '</td></tr>';
        });
        html += '</tbody></table></td></tr>';
        return html;
    }

    function toggleBatchDetail(button) {
        var row = button.closest('tr');
        var key = button.dataset.key;
        if (expandedBatches[key]) {
            delete expandedBatches[key];
            button.textContent = '+';
            var next = row.nextElementSibling;
            if (next && next.classList.contains('batch-detail-row')) next.remove();
            return;
        }
        expandedBatches[key] = true;
        button.textContent = '-';
        loadBatchDetail(button);
    }

    function todayISO() {
        var d = new Date();
        return d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0');
    }

    function auditQuery() {
        var params = new URLSearchParams();
        var from = document.getElementById('audit-from').value, to = document.getElementById('audit-to').value;
        if (from) params.set('from', from); if (to) params.set('to', to);
        var event = document.getElementById('audit-event').value, target = document.getElementById('audit-target').value;
        if (event) params.set('event_type', event); if (target) params.set('target', target);
        if (auditBefore) params.set('before_id', auditBefore);
        return params.toString();
    }
    function loadAudit(append) {
        if (!append) { auditBefore = 0; auditLoaded = 0; document.getElementById('audit-list').innerHTML = ''; }
        fetch('/api/audit?' + auditQuery()).then(function(r) { return r.json(); }).then(function(data) {
            var list = document.getElementById('audit-list');
            (data.entries || []).forEach(function(e) {
                var row = document.createElement('tr'); row.className = 'audit-row';
                var status = auditStatus(e);
                var rawData = e.data || '';
                var snippet = rawData.length > 80 ? rawData.slice(0, 77) + '...' : rawData;
                row.innerHTML = '<td>' + escapeHtml(e.id) + '</td><td class="audit-ts">' + escapeHtml(e.timestamp) + '</td><td>' + escapeHtml(e.event_type) + '</td><td>' + escapeHtml(e.source) + '</td><td>' + escapeHtml(e.target) + '</td><td>' + escapeHtml(e.operator) + '</td><td>' + escapeHtml(e.endpoint) + '</td><td class="audit-data">' + escapeHtml(snippet) + '</td><td>' + (e.http_status ? escapeHtml(e.http_status) : '&mdash;') + '</td><td><span class="audit-status-' + status.toLowerCase() + '">' + status + '</span></td><td class="audit-detail-col">' + escapeHtml(e.details || '') + '</td>';
                var details = document.createElement('tr'); details.className = 'audit-detail'; details.innerHTML = '<td colspan="11"><strong>Correlation:</strong> ' + escapeHtml(e.correlation_id) + (e.data ? '<br><strong>Data:</strong> <code>' + escapeHtml(e.data) + '</code>' : '') + '<br><strong>Hash:</strong> ' + escapeHtml(e.entry_hash) + '</td>';
                row.addEventListener('click', function() { details.classList.toggle('open'); }); list.appendChild(row); list.appendChild(details);
            });
            auditLoaded += (data.entries || []).length; auditBefore = data.next_before_id || 0; auditHasMore = !!data.has_more;
            document.getElementById('audit-count').textContent = auditLoaded + ' loaded'; document.getElementById('audit-more').style.display = auditHasMore ? '' : 'none'; document.getElementById('audit-empty').style.display = auditLoaded ? 'none' : '';
        }).catch(function() { document.getElementById('audit-count').textContent = 'Failed to load'; });
    }
    function auditStatus(entry) {
        if (entry.event_type === 'PLC_REQUEST') return 'RECEIVED';
        if (entry.event_type === 'LOFTWARE_REQUEST') return 'SENT';
        if (entry.event_type === 'PLC_RESPONSE' || entry.event_type === 'LOFTWARE_RESPONSE') return entry.success ? 'PASS' : 'FAIL';
        return entry.success ? 'PASS' : 'FAIL';
    }
    var auditFrom = document.getElementById('audit-from');
    var auditTo = document.getElementById('audit-to');
    if (auditFrom) auditFrom.value = todayISO();
    if (auditTo) auditTo.value = todayISO();
    var auditFilter = document.getElementById('audit-filter');
    var auditMore = document.getElementById('audit-more');
    var auditExport = document.getElementById('audit-export');
    if (auditFilter) auditFilter.addEventListener('click', function() { loadAudit(false); });
    if (auditMore) auditMore.addEventListener('click', function() { loadAudit(true); });
    if (auditExport) auditExport.addEventListener('click', function() { var q = auditQuery().replace(/before_id=\d+&?/, ''); window.location.href = '/api/audit/export?' + q; });

    // --- Expose for onclick handlers in dynamically generated HTML ---
    window.completeBatch = completeBatch;
    window.showConfirmDialog = showConfirmDialog;

    setAuthenticated(false);
    bindLogin();
    loadStatus();
    statusTimer = setInterval(loadStatus, 5000);
    loadCurrentUser().catch(function () {
        setAuthenticated(false);
    });
})();
