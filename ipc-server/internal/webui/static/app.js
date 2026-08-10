(function () {
    'use strict';

    const logsDiv = document.getElementById('logs');
    const countSpan = document.getElementById('log-count');
    const batchList = document.getElementById('batch-list');
    const batchCount = document.getElementById('batch-count');
    const loginError = document.getElementById('loginError');
    const batchesTab = document.querySelector('.tab[data-tab="batches"]');
    const batchesContent = document.getElementById('tab-batches');
    let logCount = 0;
    let loggedInUser = '';
    let csrfToken = '';
    let logStream = null;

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
        if (!authenticated && document.getElementById('tab-logs')) {
            document.getElementById('tab-logs').classList.add('active');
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
            startLogStream();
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
        if (name === 'batches' && loggedInUser) loadBatches();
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
            html += '<tr>' +
                '<td><button class="batch-expand-btn" data-obd="' + escapeHtml(batch.obd) + '" data-bcid="' + escapeHtml(batch.bcid) + '">+</button></td>' +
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

    function toggleBatchDetail(button) {
        var row = button.closest('tr');
        var next = row.nextElementSibling;
        if (next && next.classList.contains('batch-detail-row')) {
            next.remove();
            button.textContent = '+';
            return;
        }
        fetch('/api/batches/detail?obd=' + encodeURIComponent(button.dataset.obd) + '&bcid=' + encodeURIComponent(button.dataset.bcid))
            .then(function (r) { return r.json(); })
            .then(function (data) {
                var details = data.details || [];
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
                row.insertAdjacentHTML('afterend', html);
                button.textContent = '-';
            })
            .catch(function () {});
    }

    // --- Logs ---
    function appendLog(entry) {
        const div = document.createElement('div');
        div.className = 'log-entry';
        div.innerHTML =
            '<span class="log-ts">' + formatTs(entry.timestamp) + '</span> ' +
            '<span class="log-' + entry.level + '">[' + entry.level + ']</span> ' +
            entry.message;
        logsDiv.appendChild(div);
        logCount++;
        if (logCount > 500) {
            logsDiv.removeChild(logsDiv.firstChild);
        }
        countSpan.textContent = logCount + ' entries';
        logsDiv.scrollTop = logsDiv.scrollHeight;
    }

    // --- EventSource (logs) ---
    function startLogStream() {
        if (logStream) logStream.close();
        logStream = new EventSource('/logs/stream');
        logStream.addEventListener('init', function (e) {
            const entries = JSON.parse(e.data);
            entries.forEach(appendLog);
        });
        logStream.addEventListener('log', function (e) {
            appendLog(JSON.parse(e.data));
        });
        logStream.onerror = function () {
            countSpan.textContent = 'disconnected - reconnecting...';
        };
    }

    // --- Expose for onclick handlers in dynamically generated HTML ---
    window.completeBatch = completeBatch;
    window.showConfirmDialog = showConfirmDialog;

    setAuthenticated(false);
    bindLogin();
    loadCurrentUser().catch(function () {
        setAuthenticated(false);
    });
})();
