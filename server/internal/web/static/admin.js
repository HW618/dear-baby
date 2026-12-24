(function () {
  'use strict';

  const STORAGE_KEY = 'db_admin_auth';
  const REMEMBER_EMAIL_KEY = 'db_admin_remember_email';
  const VIEW_TITLES = {
    dashboard: '平台概览',
    services: '服务健康',
    database: '数据库',
    redis: '缓存',
    storage: '对象存储',
    backend: '后端设置',
    backup: '备份与恢复',
    apprelease: '应用升级',
    messaging: '消息通道',
    families: '家庭管理',
    registration: '注册与准入',
    reginvites: '注册邀请',
    admins: '管理员账号',
    vaccines: '疫苗库维护',
    feedback: '反馈处理',
    invites: '成员邀请',
    audit: '操作日志',
    settings: '系统设置',
  };

  const ROLE_LABELS = {
    platform_super: '平台超级管理员',
    ops: '平台运维',
    support: '平台客服',
  };

  const CATEGORY_LABELS = {
    feeding: '喂养',
    diaper: '尿布',
    sleep: '睡眠',
    status_note: '日常状况',
  };

  const CATEGORY_COLORS = {
    feeding: '#E9895B',
    diaper: '#A9C4D4',
    sleep: '#9CB380',
    status_note: '#F6C667',
  };

  const FB_CATEGORY_LABELS = {
    record_bug: '记录异常',
    feature_request: '功能建议',
    usage_question: '使用咨询',
    vaccine_reminder: '疫苗提醒',
    data_export: '数据导出',
    account_issue: '账号问题',
    other: '其他',
  };

  const MODULE_LABELS = {
    account: '账号',
    family: '家庭',
    invite: '邀请',
    config: '配置',
    content: '内容',
  };

  const OPS_TYPE_LABELS = {
    service_restart: '服务重启',
    backup_download: '备份下载',
    family_export: '家庭导出',
    manual_backup: '手动备份',
  };

  const RESET_REASONS = {
    forgot_password: '用户忘记密码',
    phone_or_email_changed: '更换手机号/邮箱',
    suspected_compromise: '账号疑似被盗',
    other: '其他原因',
  };

  const $ = (sel, root = document) => root.querySelector(sel);
  const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

  function esc(v) {
    if (v === null || v === undefined) return '';
    return String(v)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function icon(name, cls = '') {
    return `<svg class="icon ${cls}" aria-hidden="true"><use href="#i-${name}"></use></svg>`;
  }

  function fmtDateTime(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return String(iso);
    const pad = (n) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }

  function fmtBytes(bytes) {
    const b = Number(bytes || 0);
    if (b < 1024) return `${b} B`;
    if (b < 1024 * 1024) return `${(b / 1024).toFixed(1)} KB`;
    if (b < 1024 * 1024 * 1024) return `${(b / (1024 * 1024)).toFixed(1)} MB`;
    return `${(b / (1024 * 1024 * 1024)).toFixed(2)} GB`;
  }

  const state = {
    auth: null,
    captchaId: '',
    currentView: 'dashboard',
    dashRange: 7,
    dashData: null,
    donutOff: new Set(),
    servicesData: null,
    opsFilter: { status: 'all', page: 1, pageSize: 10 },
    opsData: null,
    dbData: null,
    redisData: null,
    redisKeyFilter: { prefix: 'all', q: '', limit: 50 },
    storageData: null,
    msgData: { page: 1, pageSize: 15, data: null },
    familyFilter: { q: '', status: 'all', page: 1, pageSize: 12 },
    familiesData: null,
    regPolicy: null,
    regInviteFilter: { q: '', status: 'all', page: 1, pageSize: 12 },
    regInvitesData: null,
    adminsData: [],
    vaccineFilter: { q: '', category: 'all', enabled: 'all', page: 1, pageSize: 15 },
    vaccinesData: null,
    feedbackFilter: { q: '', status: 'all', page: 1, pageSize: 12 },
    feedbackData: null,
    inviteFilter: { q: '', status: 'all', page: 1, pageSize: 12 },
    invitesData: null,
    auditFilter: { q: '', module: 'all', risk: 'all', page: 1, pageSize: 20 },
    auditData: null,
    settingsData: null,
    twoFAStatus: { enabled: false, forced: false },
    twoFALocked: false,
    activeDrawer: null,
    toastTimer: null,
  };

  /* ============ Toast & Dialog & Drawer ============ */
  function showToast(msg, tone = 'ok') {
    const el = $('#toast');
    if (!el) return;
    el.innerHTML = icon(tone === 'ok' ? 'check-circle' : 'alert', tone === 'ok' ? '' : 'alert') + `<span>${esc(msg)}</span>`;
    el.classList.add('is-on');
    clearTimeout(state.toastTimer);
    state.toastTimer = setTimeout(() => el.classList.remove('is-on'), 2800);
  }

  function copyText(text, msg = '已复制到剪贴板') {
    const done = () => showToast(msg);
    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(text).then(done).catch(() => fallbackCopy(text, done));
    } else {
      fallbackCopy(text, done);
    }
  }

  function fallbackCopy(text, done) {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    try {
      document.execCommand('copy');
    } catch (_) {}
    document.body.removeChild(ta);
    done();
  }

  function openModal(title, subtitle, bodyHTML, footHTML, opts = {}) {
    const dlg = $('#modal');
    dlg.className = 'modal' + (opts.wide ? ' modal-wide' : '') + (opts.h5 ? ' modal-h5' : '');
    dlg.dataset.locked = opts.locked ? '1' : '';
    dlg.innerHTML =
      `<div class="modal-head">` +
      `<div class="modal-title"><h2>${esc(title)}</h2>${subtitle ? `<p>${esc(subtitle)}</p>` : ''}</div>` +
      (opts.locked ? '' : `<button class="modal-close" type="button" data-modal-close aria-label="关闭">${icon('close')}</button>`) +
      `</div>` +
      `<div class="modal-body">${bodyHTML}</div>` +
      (footHTML ? `<div class="modal-foot">${footHTML}</div>` : '');
    if (!opts.locked) {
      dlg.querySelectorAll('[data-modal-close]').forEach((btn) => btn.addEventListener('click', closeModal));
    }
    if (!dlg.open) dlg.showModal();
  }

  function closeModal(force = false) {
    const dlg = $('#modal');
    if (dlg && dlg.open && (force || dlg.dataset.locked !== '1')) {
      dlg.dataset.locked = '';
      dlg.close();
    }
  }

  function openDrawer(html) {
    const layer = $('#drawerLayer');
    const drawer = $('#drawer');
    drawer.innerHTML = html;
    layer.hidden = false;
    requestAnimationFrame(() => layer.classList.add('is-open'));
    drawer.querySelectorAll('[data-drawer-close]').forEach((btn) => btn.addEventListener('click', closeDrawer));
  }

  function closeDrawer() {
    const layer = $('#drawerLayer');
    if (!layer || layer.hidden) return;
    layer.classList.remove('is-open');
    state.activeDrawer = null;
    setTimeout(() => {
      if (!layer.classList.contains('is-open')) layer.hidden = true;
    }, 220);
  }

  /* ============ HTTP & Auth ============ */
  function saveAuth(auth) {
    state.auth = auth;
    try {
      if (auth) localStorage.setItem(STORAGE_KEY, JSON.stringify(auth));
      else localStorage.removeItem(STORAGE_KEY);
    } catch (_) {}
  }

  function loadStoredAuth() {
    try {
      const raw = localStorage.getItem(STORAGE_KEY);
      if (raw) {
        const parsed = JSON.parse(raw);
        if (parsed && parsed.tokens && parsed.tokens.access_token && parsed.admin) {
          state.auth = parsed;
          return true;
        }
      }
    } catch (_) {}
    return false;
  }

  let refreshPromise = null;
  async function refreshTokens() {
    if (!state.auth || !state.auth.tokens || !state.auth.tokens.refresh_token) return false;
    if (refreshPromise) return refreshPromise;
    refreshPromise = (async () => {
      try {
        const res = await fetch('/api/v1/admin/auth/refresh', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ refresh_token: state.auth.tokens.refresh_token }),
        });
        if (!res.ok) return false;
        const tokens = await res.json();
        state.auth.tokens = tokens;
        saveAuth(state.auth);
        return true;
      } catch (_) {
        return false;
      } finally {
        refreshPromise = null;
      }
    })();
    return refreshPromise;
  }

  async function apiFetch(path, opts = {}, retry = true) {
    const headers = Object.assign({}, opts.headers || {});
    if (state.auth && state.auth.tokens && state.auth.tokens.access_token) {
      headers.Authorization = 'Bearer ' + state.auth.tokens.access_token;
    }
    let body = opts.body;
    if (body && !(body instanceof FormData) && typeof body === 'object') {
      headers['Content-Type'] = 'application/json';
      body = JSON.stringify(body);
    }
    const res = await fetch(path, { method: opts.method || 'GET', headers, body });
    if (res.status === 401 && retry && !path.startsWith('/api/v1/admin/auth/login') && !path.startsWith('/api/v1/admin/auth/refresh')) {
      const ok = await refreshTokens();
      if (ok) return apiFetch(path, opts, false);
      forceLogout('登录凭证已过期，请重新登录');
      throw new Error('登录已过期');
    }
    if (opts.raw) {
      if (!res.ok) {
        const err = await res.json().catch(() => ({ message: `HTTP ${res.status}` }));
        throw new Error(err.message || `请求失败 (${res.status})`);
      }
      return res;
    }
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      const err = new Error(data.message || `请求失败 (${res.status})`);
      err.code = data.code;
      err.status = res.status;
      throw err;
    }
    return data;
  }

  function forceLogout(msg) {
    state.twoFALocked = false;
    saveAuth(null);
    $('#appShell').hidden = true;
    $('#loginScreen').hidden = false;
    closeDrawer();
    closeModal(true);
    loadCaptcha();
    if (msg) showToast(msg, 'warn');
  }

  function hasRole(...roles) {
    return state.auth && state.auth.admin && roles.includes(state.auth.admin.role);
  }

  function badgeHTML(kind, label) {
    return `<span class="badge badge-${kind}"><i class="dot"></i>${esc(label)}</span>`;
  }

  function statusBadge(st) {
    const map = {
      active: ['sage', '正常'],
      attention: ['amber', '待关注'],
      disabled: ['danger', '已停用'],
      pending: ['coral', '待处理'],
      in_progress: ['amber', '处理中'],
      resolved: ['sage', '已解决'],
      unused: ['sage', '未使用'],
      used: ['muted', '已使用'],
      expired: ['amber', '已过期'],
      revoked: ['danger', '已撤销'],
      exhausted: ['muted', '已用尽'],
      approved: ['blue', '已批准'],
      rejected: ['danger', '已驳回'],
      completed: ['sage', '已完成'],
      healthy: ['sage', '正常'],
      warning: ['amber', '注意'],
      down: ['danger', '异常'],
      ok: ['sage', '正常'],
      failed: ['danger', '失败'],
      delivered: ['sage', '已送达'],
      queued: ['amber', '排队中'],
    };
    const [tone, txt] = map[st] || ['muted', st || '—'];
    return badgeHTML(tone, txt);
  }

  function pagerHTML(current, total, pageSize) {
    const pages = Math.max(1, Math.ceil((total || 0) / pageSize));
    let html = `<button type="button" data-page="${Math.max(1, current - 1)}" ${current <= 1 ? 'disabled' : ''} aria-label="上一页">‹</button>`;
    const start = Math.max(1, current - 2);
    const end = Math.min(pages, start + 4);
    for (let p = start; p <= end; p += 1) {
      html += `<button type="button" data-page="${p}" class="${p === current ? 'is-active' : ''}">${p}</button>`;
    }
    html += `<button type="button" data-page="${Math.min(pages, current + 1)}" ${current >= pages ? 'disabled' : ''} aria-label="下一页">›</button>`;
    return html;
  }

  function emptyRow(cols, msg) {
    return `<tr class="empty-row"><td colspan="${cols}">${icon('list')}<div>${esc(msg)}</div></td></tr>`;
  }

  /* ============ Login ============ */
  async function loadCaptcha() {
    try {
      const data = await fetch('/api/v1/admin/auth/captcha').then((r) => r.json());
      state.captchaId = data.captcha_id;
      const box = $('#captchaBox');
      if (box && data.image_data_url) {
        box.innerHTML = `<img src="${data.image_data_url}" alt="验证码" style="width:100%;height:100%;object-fit:cover;border-radius:10px" />`;
      }
    } catch (_) {}
  }

  function showLoginErr(msg) {
    const el = $('#loginError');
    el.innerHTML = `<div class="inline-error">${icon('alert')}<span>${esc(msg)}</span></div>`;
    el.hidden = false;
    el.classList.remove('is-shake');
    void el.offsetWidth;
    el.classList.add('is-shake');
  }

  async function handleLoginSubmit(e) {
    e.preventDefault();
    $('#loginError').hidden = true;
    const email = $('#loginEmail').value.trim();
    const password = $('#loginPassword').value;
    const captchaCode = $('#loginCaptcha').value.trim();
    const totpCode = $('#loginTotp').value.trim();
    if (!email || !password || !captchaCode) {
      showLoginErr('请填写管理员邮箱、密码和 4 位图形验证码');
      return;
    }
    const btn = $('#loginBtn');
    btn.disabled = true;
    try {
      const data = await apiFetch('/api/v1/admin/auth/login', {
        method: 'POST',
        body: {
          email,
          password,
          captcha_id: state.captchaId,
          captcha_code: captchaCode,
          totp_code: totpCode,
        },
      }, false);
      try {
        if ($('#rememberMe').checked) localStorage.setItem(REMEMBER_EMAIL_KEY, email);
        else localStorage.removeItem(REMEMBER_EMAIL_KEY);
      } catch (_) {}
      saveAuth(data);
      if (data.admin && data.admin.must_change_password) {
        openForcedPasswordChange();
        return;
      }
      enterConsole();
    } catch (err) {
      if (err.code === 'TWOFA_REQUIRED') {
        $('#totpField').hidden = false;
        $('#loginTotp').focus();
      }
      showLoginErr(err.message || '登录失败');
      $('#loginCaptcha').value = '';
      await loadCaptcha();
    } finally {
      btn.disabled = false;
    }
  }

  async function enterConsole() {
    $('#loginScreen').hidden = true;
    $('#appShell').hidden = false;
    const admin = state.auth.admin;
    if (admin.must_change_password) {
      state.twoFALocked = true;
      openForcedPasswordChange();
      return;
    }
    $('#topUserAvatar').textContent = (admin.name || '管')[0];
    $('#topUserName').textContent = admin.name;
    $('#topUserRole').textContent = ROLE_LABELS[admin.role] || admin.role;
    $('#popUserName').textContent = admin.name;
    $('#popUserEmail').textContent = admin.email;
    const curAdmFoot = $('#currentAdminFoot');
    if (curAdmFoot) curAdmFoot.textContent = `当前登录：${admin.name} · ${ROLE_LABELS[admin.role] || admin.role}`;
    applyRoleVisibility();
    try {
      const twofa = await apiFetch('/api/v1/admin/auth/2fa');
      state.twoFAStatus = twofa;
      if (twofa && twofa.forced && !twofa.enabled) {
        state.twoFALocked = true;
        await openEnable2FAModal({ forced: true });
        return;
      }
    } catch (_) {}
    state.twoFALocked = false;
    navigate(state.currentView || 'dashboard');
    refreshNavBadges();
  }

  function openForcedPasswordChange() {
    openModal(
      '首次登录必须修改密码',
      '当前账号仍使用初始密码，修改后需要重新登录。',
      `<form id="forcedPwdForm" class="guard-form">` +
        `<div class="field"><label class="field-label">当前密码</label><input class="input" type="password" name="current_password" required /></div>` +
        `<div class="field"><label class="field-label">新密码（12–64 位）</label><input class="input" type="password" name="new_password" minlength="12" maxlength="64" required /></div>` +
        `<div class="field"><label class="field-label">确认新密码</label><input class="input" type="password" name="confirm_password" minlength="12" maxlength="64" required /></div>` +
        `<div class="inline-error" id="modalErr" hidden></div></form>`,
      `<button class="btn btn-primary" type="submit" form="forcedPwdForm">修改并重新登录</button>`,
      { locked: true },
    );
    $('#forcedPwdForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      if (fd.get('new_password') !== fd.get('confirm_password')) {
        $('#modalErr').textContent = '两次输入的新密码不一致';
        $('#modalErr').hidden = false;
        return;
      }
      try {
        await apiFetch('/api/v1/admin/auth/change-password', {
          method: 'POST',
          body: {
            current_password: fd.get('current_password'),
            new_password: fd.get('new_password'),
          },
        });
        forceLogout('密码已修改，请重新登录');
      } catch (err) {
        $('#modalErr').textContent = err.message;
        $('#modalErr').hidden = false;
      }
    });
  }

  function applyRoleVisibility() {
    const canManageAdmins = hasRole('platform_super');
    const canSuperConfig = hasRole('platform_super');
    const canRegWrite = hasRole('platform_super', 'ops');
    const canVaccineWrite = hasRole('platform_super', 'ops');
    const canInfraWrite = hasRole('platform_super', 'ops');
    const canAppWrite = hasRole('platform_super', 'ops');
    if ($('#addAdmin')) $('#addAdmin').hidden = !canManageAdmins;
    if ($('#saveRegistration')) $('#saveRegistration').hidden = !canRegWrite;
    if ($('#createRegInvite')) $('#createRegInvite').hidden = !canRegWrite;
    if ($('#addVaccine')) $('#addVaccine').hidden = !canVaccineWrite;
    if ($('#importVaccines')) $('#importVaccines').hidden = !canVaccineWrite;
    if ($('#exportAudit')) $('#exportAudit').hidden = !hasRole('platform_super', 'ops');
    $$('[data-action="edit-db"],[data-action="edit-storage"],[data-action="edit-smtp"],[data-action="edit-sms"]').forEach((el) => {
      el.disabled = !canSuperConfig;
      el.title = canSuperConfig ? '' : '仅平台超级管理员可修改配置';
    });
    $$('[data-action="request-restart"],[data-action="clean-orphans"],[data-action="clear-cache"],[data-action="backup-db"],#testMessaging,[data-action="test-email"],[data-action="test-sms"],[data-action="test-redis"],#redisDeletePrefixBtn').forEach((el) => {
      el.disabled = !canInfraWrite;
    });
    if ($('[data-action="release-upload"]')) $('[data-action="release-upload"]').hidden = !canAppWrite;
    if ($('[data-action="release-policy-save"]')) $('[data-action="release-policy-save"]').hidden = !canAppWrite;
    ['#releaseMinVersion', '#releaseRetention', '#releaseIosUrl', '#releaseDownloadEnabled'].forEach((sel) => {
      const el = $(sel);
      if (el) el.disabled = !canAppWrite;
    });
  }

  async function refreshNavBadges() {
    try {
      const [fb, regInv, memInv] = await Promise.all([
        apiFetch('/api/v1/admin/feedback?status=pending&page=1&page_size=1'),
        apiFetch('/api/v1/admin/registration/invites?status=active&page=1&page_size=1'),
        apiFetch('/api/v1/admin/member-invites?status=unused&page=1&page_size=1'),
      ]);
      if ($('#navFeedbackCount')) $('#navFeedbackCount').textContent = fb.counts ? fb.counts.pending : fb.total;
      if ($('#navRegInviteCount')) $('#navRegInviteCount').textContent = regInv.stats ? regInv.stats.usable_count : regInv.total;
      if ($('#navInviteCount')) $('#navInviteCount').textContent = memInv.total || 0;
      const pendingTotal = (fb.counts ? fb.counts.pending : 0) + (regInv.stats ? regInv.stats.expiring_24h : 0);
      if ($('#notifDot')) $('#notifDot').hidden = pendingTotal === 0;
    } catch (_) {}
  }

  /* ============ Navigation ============ */
  function navigate(view) {
    if (state.twoFALocked) {
      openEnable2FAModal({ forced: true });
      return;
    }
    if (!VIEW_TITLES[view]) view = 'dashboard';
    if (state.currentView === 'backup' && view !== 'backup') stopBackupPoll();
    state.currentView = view;
    $$('.nav-item[data-view]').forEach((el) => el.classList.toggle('is-active', el.dataset.view === view));
    $$('.page-view').forEach((sec) => {
      sec.hidden = sec.dataset.view !== view;
    });
    $('#crumbCurrent').textContent = VIEW_TITLES[view] || view;
    $('#sidebar').classList.remove('is-open');
    loadViewData(view);
  }

  function loadViewData(view) {
    switch (view) {
      case 'dashboard':
        return loadDashboard();
      case 'services':
        return loadServices();
      case 'database':
        return loadDatabase();
      case 'redis':
        return loadRedis();
      case 'storage':
        return loadStorage();
      case 'backend':
        return loadBackend();
      case 'backup':
        return loadBackups();
      case 'apprelease':
        return loadReleases();
      case 'messaging':
        return loadMessaging();
      case 'families':
        return loadFamilies();
      case 'registration':
        return loadRegistration();
      case 'reginvites':
        return loadRegInvites();
      case 'admins':
        return loadAdmins();
      case 'vaccines':
        return loadVaccines();
      case 'feedback':
        return loadFeedback();
      case 'invites':
        return loadMemberInvites();
      case 'audit':
        return loadAuditLogs();
      case 'settings':
        return loadSettings();
    }
  }

  /* ============ Dashboard ============ */
  async function loadDashboard() {
    try {
      const [dash, fams, fbs] = await Promise.all([
        apiFetch(`/api/v1/admin/dashboard?days=${state.dashRange}`),
        apiFetch('/api/v1/admin/families?page=1&page_size=5'),
        apiFetch('/api/v1/admin/feedback?page=1&page_size=4'),
      ]);
      state.dashData = dash;
      const top4 = (dash.services || []).slice(0, 4);
      const iconMap = { api: 'activity', database: 'database', cache: 'refresh', storage: 'cloud' };
      $('#dashHealthStrip').innerHTML = top4
        .map((n) => {
          const cls = n.state === 'down' ? 'is-down' : n.state === 'warning' ? 'is-warn' : '';
          const stText = n.state === 'down' ? '异常' : n.state === 'warning' ? '注意' : '正常';
          const latText = typeof n.latency_ms === 'number' ? ` · ${n.latency_ms}ms` : '';
          return `<div class="health-card ${cls}">` +
            `<span class="h-icon">${icon(iconMap[n.key] || 'activity')}</span>` +
            `<div class="health-main"><strong>${esc(n.name)}</strong><span>${esc(n.meta)}${esc(latText)}</span></div>` +
            `<span class="health-state"><i></i>${stText}</span></div>`;
        })
        .join('');

      $('#kpiFamilies').innerHTML = `${dash.kpis.total_families}<small>个</small>`;
      $('#kpiActive').innerHTML = `${dash.kpis.active_7d_families}<small>个</small>`;
      $('#kpiRecords').innerHTML = `${dash.kpis.today_records}<small>条</small>`;
      $('#kpiPending').innerHTML = `${dash.kpis.pending_feedback}<small>条</small>`;
      renderDashboardLineChart();
      renderDashboardDonut();

      const rf = $('#recentFamilies');
      const famItems = fams.items || [];
      rf.innerHTML = famItems.length
        ? famItems
            .map(
              (f, i) =>
                `<button class="mini-row" type="button" data-open-family="${esc(f.family_code)}">` +
                `<span class="avatar sm ${['', 'sage', 'amber', 'blue'][i % 4]}">${esc((f.baby_nickname || f.name || '家')[0])}</span>` +
                `<span class="mini-main"><span class="mini-title">${esc(f.name)} (${esc(f.family_code)})</span>` +
                `<span class="mini-sub">${esc(f.baby_nickname || '未建档')} · ${esc(f.baby_age_label || '—')} · ${f.members_count} 位成员</span></span>` +
                `<span class="mini-side">${statusBadge(f.status)}<span class="mini-time">${fmtDateTime(f.registered_at)}</span></span></button>`,
            )
            .join('')
        : '<div class="dash-empty">暂无注册家庭</div>';

      const rfb = $('#recentFeedback');
      const fbItems = fbs.items || [];
      rfb.innerHTML = fbItems.length
        ? fbItems
            .map(
              (f) =>
                `<button class="mini-row" type="button" data-open-feedback="${esc(f.id)}">` +
                `<span class="avatar sm amber">${esc((f.contact_name || f.family_name || '反')[0])}</span>` +
                `<span class="mini-main"><span class="mini-title">${esc(f.ticket_no)} · ${esc(FB_CATEGORY_LABELS[f.category] || f.category)}</span>` +
                `<span class="mini-sub">${esc(f.family_name)} · ${esc(f.content)}</span></span>` +
                `<span class="mini-side">${statusBadge(f.status)}<span class="mini-time">${fmtDateTime(f.created_at)}</span></span></button>`,
            )
            .join('')
        : '<div class="dash-empty">暂无用户反馈</div>';
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  function renderDashboardLineChart() {
    const host = $('#lineChartHost');
    if (!host || !state.dashData) return;
    const data = state.dashData.daily_trends || [];
    if (!data.length) {
      host.innerHTML = '<div class="dash-empty">暂无趋势数据</div>';
      return;
    }
    const width = 760;
    const height = 252;
    const pad = { l: 42, r: 16, t: 20, b: 30 };
    const plotW = width - pad.l - pad.r;
    const plotH = height - pad.t - pad.b;
    const maxVal = Math.max(5, ...data.map((d) => Math.max(d.records_count, d.active_families)));
    const step = plotW / data.length;
    const barW = Math.min(18, step * 0.44);
    const baseY = pad.t + plotH;

    let grid = '';
    for (let i = 0; i <= 5; i += 1) {
      const val = Math.round((maxVal * i) / 5);
      const y = pad.t + plotH - (i / 5) * plotH;
      grid += `<line x1="${pad.l}" y1="${y}" x2="${width - pad.r}" y2="${y}" stroke="rgba(62,44,35,.08)" stroke-width="1"/>` +
        `<text x="${pad.l - 8}" y="${y + 3.5}" text-anchor="end" font-size="9.5" fill="#B09A89">${val}</text>`;
    }

    let bars = '';
    const linePts = [];
    let hits = '';
    data.forEach((d, i) => {
      const cx = pad.l + step * (i + 0.5);
      const h = (d.records_count / maxVal) * plotH;
      if (h > 0) {
        bars += `<rect x="${cx - barW / 2}" y="${baseY - h}" width="${barW}" height="${h}" rx="3" fill="#E9895B" opacity=".88"/>`;
        if (d.records_count > 0 && data.length <= 14) {
          bars += `<text x="${cx}" y="${baseY - h - 5}" text-anchor="middle" font-size="9" font-weight="700" fill="#B85E33">${d.records_count}</text>`;
        }
      }
      const dy = pad.t + plotH - (d.active_families / maxVal) * plotH;
      linePts.push([cx, dy]);
      const every = Math.ceil(data.length / 7);
      if (i % every === 0 || i === data.length - 1) {
        grid += `<text x="${cx}" y="${height - 8}" text-anchor="middle" font-size="9" fill="#B09A89">${esc(d.date.slice(5))}</text>`;
      }
      hits += `<rect class="chart-hit" data-idx="${i}" x="${cx - step / 2}" y="${pad.t}" width="${step}" height="${plotH}" fill="rgba(0,0,0,0)"/>`;
    });

    const line = linePts.map((p) => `${p[0].toFixed(1)},${p[1].toFixed(1)}`).join(' ');
    const area = `M${linePts[0][0].toFixed(1)},${baseY} L${linePts.map((p) => `${p[0].toFixed(1)},${p[1].toFixed(1)}`).join(' L')} L${linePts[linePts.length - 1][0].toFixed(1)},${baseY} Z`;
    const dots = linePts.map((p) => `<circle cx="${p[0].toFixed(1)}" cy="${p[1].toFixed(1)}" r="3.1" fill="#9CB380" stroke="#fff" stroke-width="1.6"/>`).join('');
    host.innerHTML =
      `<svg class="chart-svg" viewBox="0 0 ${width} ${height}">${grid}<path d="${area}" fill="rgba(156,179,128,.13)"/>` +
      `<polyline points="${line}" fill="none" stroke="#9CB380" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"/>` +
      `${dots}${bars}${hits}</svg><div class="chart-tip" id="chartTip"></div>`;
    const tip = $('#chartTip');
    $$('.chart-hit', host).forEach((hit) => {
      const show = () => {
        const d = data[Number(hit.dataset.idx)];
        const rect = hit.getBoundingClientRect();
        const hostRect = host.getBoundingClientRect();
        tip.innerHTML = `<strong>${esc(d.date)}</strong> · 记录 ${d.records_count} 条 · 日活 ${d.active_families} 个家庭`;
        tip.style.left = Math.max(80, Math.min(hostRect.width - 80, rect.left - hostRect.left + rect.width / 2)) + 'px';
        tip.style.top = Math.max(40, rect.top - hostRect.top + 8) + 'px';
        tip.classList.add('is-on');
      };
      hit.addEventListener('mouseenter', show);
      hit.addEventListener('mousemove', show);
      hit.addEventListener('mouseleave', () => tip.classList.remove('is-on'));
    });
  }

  function renderDashboardDonut() {
    const host = $('#donutHost');
    const legend = $('#donutLegend');
    if (!host || !legend || !state.dashData) return;
    const items = state.dashData.record_distribution || [];
    const totalAll = items.reduce((s, t) => s + t.count, 0);
    const visible = items.filter((t) => !state.donutOff.has(t.category));
    const total = visible.reduce((s, t) => s + t.count, 0);
    const C = 2 * Math.PI * 54;
    let offset = 0;
    const circles = visible
      .map((t) => {
        const len = total ? (t.count / total) * C : 0;
        const seg = Math.max(0, len - 3);
        const color = CATEGORY_COLORS[t.category] || '#E9895B';
        const c = `<circle cx="79" cy="79" r="54" fill="none" stroke="${color}" stroke-width="17" stroke-dasharray="${seg} ${C - seg}" stroke-dashoffset="${-offset}" transform="rotate(-90 79 79)"></circle>`;
        offset += len;
        return c;
      })
      .join('');
    host.innerHTML = `<svg class="donut-svg" viewBox="0 0 158 158"><circle cx="79" cy="79" r="54" fill="none" stroke="#F8EDDF" stroke-width="17"/>${circles}</svg>`;
    $('#donutTotal').textContent = total.toLocaleString();
    legend.innerHTML = items
      .map((t) => {
        const pct = totalAll ? Math.round((t.count / totalAll) * 100) : 0;
        const color = CATEGORY_COLORS[t.category] || '#E9895B';
        return `<button class="donut-row ${state.donutOff.has(t.category) ? 'is-off' : ''}" type="button" data-donut="${esc(t.category)}">` +
          `<span class="dot" style="background:${color}"></span>${esc(CATEGORY_LABELS[t.category] || t.category)}` +
          `<strong>${t.count}</strong><small>${pct}%</small></button>`;
      })
      .join('');
    $$('.donut-row', legend).forEach((btn) => {
      btn.addEventListener('click', () => {
        const k = btn.dataset.donut;
        if (state.donutOff.has(k)) state.donutOff.delete(k);
        else state.donutOff.add(k);
        renderDashboardDonut();
      });
    });
  }

  /* ============ Sensitive Action Guard Modal ============ */
  function openSensitiveModal({ title, subtitle, warnText, extraFieldsHTML = '', submitLabel = '确认提交', onSubmit }) {
    openModal(
      title,
      subtitle,
      `<form id="sensitiveForm" class="guard-form">` +
        `<div class="guard-warn">${icon('alert')}<div>${esc(warnText)}</div></div>` +
        extraFieldsHTML +
        `<div class="field"><label class="field-label">变更/操作原因（4–300 字）<span class="req">*</span></label>` +
        `<input class="input" name="reason" minlength="4" maxlength="300" required placeholder="请填写操作原因，将记入审计日志" /></div>` +
        `<div class="field"><label class="field-label">管理员登录密码复验<span class="req">*</span></label>` +
        `<input class="input" name="admin_password" type="password" required placeholder="重新输入当前管理员密码" /></div>` +
        `<label class="check-line"><input type="checkbox" name="ack" required /><span>我已核对操作对象并确认承担此变更影响</span></label>` +
        `<div class="inline-error" id="modalErr" hidden></div>` +
        `</form>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>` +
        `<button class="btn btn-primary" type="submit" form="sensitiveForm">${esc(submitLabel)}</button>`,
    );
    const form = $('#sensitiveForm');
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      const errEl = $('#modalErr');
      errEl.hidden = true;
      const fd = new FormData(form);
      const reason = String(fd.get('reason') || '').trim();
      const adminPassword = String(fd.get('admin_password') || '');
      const ack = Boolean(fd.get('ack'));
      if (reason.length < 4 || !adminPassword || !ack) {
        errEl.textContent = '请完整填写原因（至少 4 字）、密码并勾选确认';
        errEl.hidden = false;
        return;
      }
      try {
        await onSubmit({ reason, admin_password: adminPassword, ack, formData: fd });
        closeModal();
      } catch (err) {
        errEl.textContent = err.message || '操作失败';
        errEl.hidden = false;
      }
    });
  }

  /* ============ Services & Ops Requests ============ */
  async function loadServices() {
    try {
      const [svc, ops, tls] = await Promise.all([
        apiFetch('/api/v1/admin/services'),
        hasRole('platform_super', 'ops')
          ? apiFetch(`/api/v1/admin/ops-requests?status=${state.opsFilter.status}&page=${state.opsFilter.page}&page_size=${state.opsFilter.pageSize}`)
          : Promise.resolve({ total: 0, items: [] }),
        hasRole('platform_super', 'ops')
          ? apiFetch('/api/v1/admin/system/tls-certificate').catch(() => null)
          : Promise.resolve(null),
      ]);
      state.servicesData = svc;
      state.opsData = ops;

      const tlsAlert = tls && (tls.alert_level === 'expiring' || tls.alert_level === 'expired') ? tls : null;
      const hasDown = (svc.nodes || []).some((n) => n.state === 'down') || (tlsAlert && tlsAlert.alert_level === 'expired');
      const hasWarn = !hasDown && Boolean(tlsAlert);
      const overallEl = $('#serviceOverallBadge');
      overallEl.className = 'badge ' + (hasDown ? 'badge-danger' : hasWarn ? 'badge-amber' : 'badge-sage');
      overallEl.innerHTML = `<i class="dot"></i>${hasDown ? '存在异常' : hasWarn ? '存在告警' : '运行正常'}`;

      $('#serviceList').innerHTML = (svc.nodes || [])
        .map((n, idx) => {
          const isApiNode = idx === 0 || /api/i.test(String(n.name || ''));
          const certNote = isApiNode && tlsAlert
            ? ` · ${tlsAlert.alert_level === 'expired' ? 'HTTPS 证书已过期' : `HTTPS 证书将在 ${tlsAlert.days_remaining} 天后过期`}`
            : '';
          const nodeState = isApiNode && tlsAlert
            ? (tlsAlert.alert_level === 'expired' ? 'down' : 'warning')
            : n.state;
          return `<div class="member-row">` +
            `<div class="member-main"><strong>${esc(n.name)}${n.backend ? ` · <span class="mono">${esc(n.backend)}</span>` : ''}</strong><span>${esc(n.meta)}${typeof n.latency_ms === 'number' ? ` · ${n.latency_ms}ms` : ''}${esc(certNote)}</span></div>` +
            `${statusBadge(nodeState)}</div>`;
        })
        .join('');

      const v = svc.version_info || {};
      $('#servicesVersionKV').innerHTML =
        `<div class="kv-item"><dt>服务版本</dt><dd class="mono">${esc(v.version)}</dd></div>` +
        `<div class="kv-item"><dt>构建时间</dt><dd class="mono">${esc(v.build_time)}</dd></div>` +
        `<div class="kv-item"><dt>迁移版本</dt><dd class="mono">${esc(v.migration_version)}</dd></div>` +
        `<div class="kv-item"><dt>发布人</dt><dd>${esc(v.last_deployer)}</dd></div>`;

      $('#cronTbody').innerHTML = (svc.cron_jobs || []).length
        ? svc.cron_jobs
            .map(
              (c) =>
                `<tr><td>${esc(c.name)}</td><td class="cell-muted">${esc(c.frequency)}</td>` +
                `<td class="cell-muted mono">${fmtDateTime(c.last_run_at)}</td>` +
                `<td class="cell-muted mono">${fmtDateTime(c.next_run_at)}</td>` +
                `<td class="cell-muted mono">${c.duration_ms != null ? `${c.duration_ms} ms` : '—'}</td>` +
                `<td>${statusBadge(c.status)}</td></tr>`,
            )
            .join('')
        : emptyRow(6, '暂无定时任务');

      renderOpsRequests();
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  function renderOpsRequests() {
    const card = $('#opsRequestsCard');
    if (!hasRole('platform_super', 'ops')) {
      card.hidden = true;
      return;
    }
    card.hidden = false;
    const ops = state.opsData || { total: 0, items: [] };
    const items = ops.items || [];
    const curID = state.auth && state.auth.admin ? state.auth.admin.id : '';
    const isSuper = hasRole('platform_super');

    $('#opsTbody').innerHTML = items.length
      ? items
          .map((o) => {
            const canApprove = isSuper && o.status === 'pending' && o.requested_by !== curID;
            const canReject = isSuper && o.status === 'pending' && o.requested_by !== curID;
            const canComplete = o.status === 'approved';
            return `<tr>` +
              `<td><strong>${esc(OPS_TYPE_LABELS[o.request_type] || o.request_type)}</strong></td>` +
              `<td class="mono cell-muted">${esc(o.target_id || '—')}</td>` +
              `<td class="truncate">${esc(o.reason)}</td>` +
              `<td>${esc(o.requested_by_name)}</td>` +
              `<td class="cell-muted">${esc(o.approved_by_name || '—')}</td>` +
              `<td>${statusBadge(o.status)}</td>` +
              `<td class="cell-muted mono">${fmtDateTime(o.created_at)}</td>` +
              `<td><div class="ops-actions">` +
              (canApprove ? `<button class="btn btn-soft btn-sm" type="button" data-ops-approve="${esc(o.id)}">批准</button>` : '') +
              (canReject ? `<button class="btn btn-danger btn-sm" type="button" data-ops-reject="${esc(o.id)}">驳回</button>` : '') +
              (canComplete ? `<button class="btn btn-ghost btn-sm" type="button" data-ops-complete="${esc(o.id)}">标记完成</button>` : '') +
              `</div></td></tr>`;
          })
          .join('')
      : emptyRow(8, '暂无运维审批申请单');

    $('#opsFoot').textContent = `共 ${ops.total || 0} 条申请单`;
    $('#opsPager').innerHTML = pagerHTML(state.opsFilter.page, ops.total || 0, state.opsFilter.pageSize);
  }

  function secretSourceLabel(src, configured) {
    if (!configured) return '未配置';
    if (src === 'console') return '已配置（控制台加密托管 · 不可查看）';
    if (src === 'env') return '已配置（环境变量 · 不可查看）';
    return '已配置 · 不可查看';
  }

  function fmtUptime(seconds) {
    const s = Number(seconds || 0);
    if (s < 60) return `${s} 秒`;
    if (s < 3600) return `${Math.floor(s / 60)} 分钟`;
    if (s < 86400) return `${Math.floor(s / 3600)} 小时 ${Math.floor((s % 3600) / 60)} 分`;
    return `${Math.floor(s / 86400)} 天 ${Math.floor((s % 86400) / 3600)} 小时`;
  }

  /* ============ Database ============ */
  function renderBackendStrip(el, data) {
    if (!el) return;
    const active = data.active || data;
    const items = [
      ['数据库', data.backend || (active.database && active.database.backend), active.database && active.database.backend],
      ['缓存', data.backend || (active.cache && active.cache.backend), active.cache && active.cache.backend],
      ['对象存储', data.backend || (active.storage && active.storage.backend), active.storage && active.storage.backend],
    ];
    el.innerHTML = items
      .filter((it) => it[2])
      .map((it) => `<span class="cs-pill">${esc(it[0])} · <span class="mono">${esc(it[2])}</span></span>`)
      .join('');
    const meta = [];
    if (data.config_source) meta.push(`来源 ${esc(data.config_source)}`);
    if (data.restart_required) meta.push('有待重启配置');
    if (meta.length) el.innerHTML += `<span class="cs-pill">${meta.join(' · ')}</span>`;
  }

  async function loadDatabase() {
    try {
      const d = await apiFetch('/api/v1/admin/system/database');
      state.dbData = d;
      renderBackendStrip($('#dbBackendStrip'), d);
      const badge = $('#dbStateBadge');
      if (badge) {
        badge.className = 'badge ' + (d.status === 'healthy' ? 'badge-sage' : d.status === 'warning' ? 'badge-amber' : 'badge-danger');
        badge.innerHTML = `<i class="dot"></i>${d.status === 'healthy' ? '连接正常' : d.status === 'warning' ? '注意' : '异常'}`;
      }
      const cfg = d.config || {};
      const pg = cfg.postgres;
      const lite = cfg.sqlite;
      const kv = [];
      if (d.backend === 'postgres' && pg) {
        kv.push(['主机', `${pg.host}:${pg.port}`], ['数据库', pg.db_name], ['用户', pg.db_user], ['SSL', pg.ssl_mode],
          ['连接池', pg.pool_summary || `${pg.pool_min}/${pg.pool_max}`], ['密码', pg.password_configured ? '已配置' : '未配置']);
      } else if (lite) {
        kv.push(['路径', lite.path], ['WAL', lite.journal_mode || 'WAL'], ['synchronous', lite.synchronous], ['busy_timeout', `${lite.busy_timeout_ms} ms`]);
      }
      kv.push(['迁移版本', d.migration_version || '—']);
      $('#dbConfigKV').innerHTML = kv.map(([k, v]) => `<div class="kv-item"><dt>${esc(k)}</dt><dd class="mono">${esc(v)}</dd></div>`).join('');
      const m = (d.metrics && (d.metrics.postgres || d.metrics.sqlite)) || {};
      const rows = d.backend === 'postgres'
        ? [['活跃连接', m.active_connections], ['最大连接', m.max_connections], ['库大小', fmtBytes(m.db_size_bytes)], ['平均查询', `${m.avg_query_ms || 0} ms`], ['复制角色', m.replication_role || 'primary']]
        : [['文件大小', fmtBytes(m.db_size_bytes)], ['WAL 大小', fmtBytes(m.wal_size_bytes)], ['页数', m.page_count], ['完整性', m.integrity_status || '—']];
      $('#dbMetricsGrid').innerHTML = rows.map(([k, v]) => `<div class="stat-mini"><strong>${esc(v == null ? '—' : v)}</strong><span>${esc(k)}</span></div>`).join('');
      $('#dbMetricsMeter').innerHTML = `<span>后端 ${esc(d.backend)}</span><span>配置来源 ${esc(d.config_source)}</span>`;
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  async function loadRedis() {
    try {
      const d = await apiFetch('/api/v1/admin/system/cache');
      state.cacheData = d;
      renderBackendStrip($('#cacheBackendStrip'), d);
      const badge = $('#cacheStateBadge');
      if (badge) {
        badge.className = 'badge ' + (d.status === 'healthy' ? 'badge-sage' : d.status === 'warning' ? 'badge-amber' : 'badge-danger');
        badge.innerHTML = `<i class="dot"></i>${d.status === 'healthy' ? '连接正常' : d.status === 'warning' ? '注意' : '异常'}`;
      }
      const cfg = d.config || {};
      const kv = [['后端', d.backend], ['配置来源', d.config_source], ['延迟', d.latency_ms != null ? `${d.latency_ms} ms` : '—']];
      if (d.backend === 'redis' && cfg.redis) {
        kv.push(['地址', cfg.redis.addr], ['DB', cfg.redis.db], ['密码', cfg.redis.password_configured ? '已配置' : '无']);
      } else if (cfg.none) {
        kv.push(['临时态表', cfg.none.storage_table]);
      }
      if (d.env_overrides && d.env_overrides.length) kv.push(['环境变量锁定', d.env_overrides.join('、')]);
      $('#cacheConfigKV').innerHTML = kv.map(([k, v]) => `<div class="kv-item"><dt>${esc(k)}</dt><dd class="mono">${esc(v)}</dd></div>`).join('');
      if (d.backend === 'redis' && d.metrics && d.metrics.redis) {
        const m = d.metrics.redis;
        const rows = [['版本', m.version], ['连接客户端', m.connected_clients], ['内存', m.used_memory_human || fmtBytes(m.used_memory_bytes)], ['命中率', `${(m.hit_rate_percent || 0).toFixed(1)}%`], ['键总数', m.total_keys], ['OPS', m.ops_per_sec]];
        $('#cacheMetricsGrid').innerHTML = rows.map(([k, v]) => `<div class="stat-mini"><strong>${esc(v == null ? '—' : v)}</strong><span>${esc(k)}</span></div>`).join('');
        $('#cacheMetricsMeter').innerHTML = `<span>uptime ${esc(m.uptime_seconds)}s</span><span>${esc(m.version || '')}</span>`;
      } else {
        const m = (d.metrics && d.metrics.none) || {};
        const rows = [['活跃键', m.active_keys], ['待清理', m.expired_pending_keys], ['后端', '数据库临时态']];
        $('#cacheMetricsGrid').innerHTML = rows.map(([k, v]) => `<div class="stat-mini"><strong>${esc(v == null ? '—' : v)}</strong><span>${esc(k)}</span></div>`).join('');
        $('#cacheMetricsMeter').innerHTML = '<span>ephemeral_kv</span><span>会话吊销仍以数据库为准</span>';
      }
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  async function loadStorage() {
    try {
      const d = await apiFetch('/api/v1/admin/storage');
      state.storageData = d;
      renderBackendStrip($('#storageBackendStrip'), d);
      const cfg = d.config || {};
      const s3 = cfg.s3 || {};
      const local = cfg.local || {};
      const kv = [['后端', d.backend], ['配置来源', d.config_source], ['状态', d.status]];
      if (d.backend === 's3') {
        kv.push(['Endpoint', s3.endpoint], ['Bucket', s3.bucket_masked], ['Region', s3.region], ['Path-Style', s3.use_path_style ? '是' : '否'], ['Access Key', s3.access_key_masked || '—'], ['Secret', s3.secret_configured ? '已配置' : '未配置'], ['单文件上限', `${s3.max_file_mb || '—'} MB`]);
      } else {
        kv.push(['目录', local.root_dir], ['单文件上限', `${local.max_file_mb || '—'} MB`]);
      }
      if (d.env_overrides && d.env_overrides.length) kv.push(['环境变量锁定', d.env_overrides.join('、')]);
      $('#storageConfigKV').innerHTML = kv.map(([k, v]) => `<div class="kv-item"><dt>${esc(k)}</dt><dd class="mono">${esc(v == null ? '—' : v)}</dd></div>`).join('');
      const m = d.metrics || {};
      const rows = [['已用容量', fmtBytes(m.used_bytes)], ['文件总数', m.total_files], ['本机文件', m.local_files], ['S3 文件', m.s3_files], ['孤儿文件', m.orphan_count], ['孤儿容量', fmtBytes(m.orphan_bytes)]];
      $('#storageMetricsGrid').innerHTML = rows.map(([k, v]) => `<div class="stat-mini"><strong>${esc(v == null ? '—' : v)}</strong><span>${esc(k)}</span></div>`).join('');
      const pct = m.quota_bytes ? Math.min(100, (m.used_bytes / m.quota_bytes) * 100) : 0;
      $('#storageUsageBar').style.width = `${pct.toFixed(1)}%`;
      $('#storageMetricsMeter').innerHTML = `<span>容量占用 ${pct.toFixed(2)}%</span><span>孤儿 ${m.orphan_count || 0} 个</span>`;
      const badge = $('#orphanBadge');
      if (badge) badge.innerHTML = `<i class="dot"></i>${m.orphan_count || 0} 个`;
      const note = $('#orphanNote');
      if (note) note.textContent = m.orphan_count ? `发现 ${m.orphan_count} 个无引用对象，清理需二次确认并写审计日志。` : '未发现孤儿对象。';
      const label = $('#storageBackendLabel');
      if (label) label.textContent = d.backend === 's3' ? 'S3 兼容 / MinIO' : '本地文件系统';
      const tree = $('#storagePathTree');
      if (tree) {
        const root = d.backend === 's3'
          ? `s3://${s3.bucket_masked || '<bucket>'}/media/`
          : `${(local.root_dir || 'DATA_DIR/media').replace(/\/+$/, '')}/`;
        tree.innerHTML =
          `${esc(root)}\n` +
          `├── originals/YYYY/MM/<span class="np">{family_id}</span>/<span class="np">{purpose}</span>/   # 原图与视频（健康报告与护理照片 / 相册 / 头像）\n` +
          `└── thumbnails/YYYY/MM/<span class="np">{family_id}</span>/<span class="np">{purpose}</span>/  # 缩略图缓存（可由原图重建）`;
      }
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  async function loadBackend() {
    try {
      const d = await apiFetch('/api/v1/admin/system/backends');
      state.backendData = d;
      renderBackendStrip($('#backendBackendStrip'), d);
      $('#backendSourceBadge').textContent = d.config_source;
      const overrides = d.env_overrides || [];
      $('#backendConfigSource').innerHTML = [
        `<span class="cs-pill">server_id · <span class="mono">${esc(d.server_id)}</span></span>`,
        `<span class="cs-pill">来源 · ${esc(d.config_source)}</span>`,
        `<span class="cs-pill">待重启 · ${d.restart_required ? '是' : '否'}</span>`,
        overrides.length ? `<span class="cs-pill">env 覆盖 · ${esc(overrides.join('、'))}</span>` : '<span class="cs-pill">无环境变量覆盖</span>',
      ].join('');
      $('#backendPendingBanner').hidden = !d.restart_required;
      $('#backendDbCurrent').textContent = `当前：${d.active.database.backend}`;
      $('#backendCacheCurrent').textContent = `当前：${d.active.cache.backend}`;
      $('#backendStorageCurrent').textContent = `当前：${d.active.storage.backend}`;
      renderBackendSelect('#backendDbChoices', 'db', d.available.database, d.active.database.backend);
      renderBackendSelect('#backendCacheChoices', 'cache', d.available.cache, d.active.cache.backend);
      renderBackendSelect('#backendStorageChoices', 'storage', d.available.storage, d.active.storage.backend);
      $('#backendTestResult').innerHTML = d.statuses
        ? ['database', 'cache', 'storage'].map((k) => `<span class="cs-pill">${k} · ${esc(d.statuses[k].status)}${d.statuses[k].latency_ms != null ? ' · ' + d.statuses[k].latency_ms + 'ms' : ''}</span>`).join('')
        : '<span class="cs-pill">尚未运行测试</span>';
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  function renderBackendSelect(sel, key, options, current) {
    const el = $(sel);
    if (!el) return;
    if (!state.backendChoice) state.backendChoice = {};
    if (!state.backendChoice[key]) state.backendChoice[key] = current;
    el.innerHTML = `<label class="field"><span class="field-label">目标后端</span><select class="select" id="backend-${key}-select">` +
      (options || []).map((o) => `<option value="${esc(o.id)}" ${o.id === state.backendChoice[key] ? 'selected' : ''}>${esc(o.name)}${o.requires_external_service ? '（外部服务）' : ''}</option>`).join('') +
      `</select></label>`;
    const select = $(`#backend-${key}-select`);
    if (select) select.addEventListener('change', () => { state.backendChoice[key] = select.value; });
  }

  function backendRequestBody() {
    const d = state.backendData;
    const active = d.active;
    const db = Object.assign({ backend: (state.backendChoice && state.backendChoice.db) || active.database.backend }, active.database);
    const cache = Object.assign({ backend: (state.backendChoice && state.backendChoice.cache) || active.cache.backend }, active.cache);
    const storage = Object.assign({ backend: (state.backendChoice && state.backendChoice.storage) || active.storage.backend }, active.storage);
    db.backend = (state.backendChoice && state.backendChoice.db) || active.database.backend;
    cache.backend = (state.backendChoice && state.backendChoice.cache) || active.cache.backend;
    storage.backend = (state.backendChoice && state.backendChoice.storage) || active.storage.backend;
    return { database: db, cache: cache, storage: storage };
  }

  function stopBackupPoll() {
    if (state.backupPollTimer) {
      clearTimeout(state.backupPollTimer);
      state.backupPollTimer = null;
    }
  }

  function scheduleBackupPoll() {
    stopBackupPoll();
    if (state.currentView !== 'backup') return;
    state.backupPollTimer = setTimeout(() => {
      state.backupPollTimer = null;
      if (state.currentView === 'backup') loadBackups({ silent: true });
    }, 3000);
  }

  window.addEventListener('beforeunload', stopBackupPoll);

  function renderTLSCertificate(tls) {
    const badge = $('#tlsModeBadge');
    const body = $('#tlsCertBody');
    if (!badge || !body) return;
    if (!tls) {
      badge.className = 'badge badge-muted';
      badge.innerHTML = '<i class="dot"></i>无权限或未读取';
      body.innerHTML = '<div class="v15-tls-panel"><span class="cell-muted">仅平台超管与运维可查看服务器 TLS 证书详情。</span></div>';
      return;
    }
    const modeLabels = {
      builtin_self_signed: '内置自签名证书',
      builtin_custom: '内置自定义证书',
      reverse_proxy: '反向代理终止 TLS',
      disabled: '未开启 HTTPS',
    };
    const modeText = modeLabels[tls.tls_mode] || tls.tls_mode || '未知';
    if (tls.tls_mode === 'disabled') {
      badge.className = 'badge badge-muted';
      badge.innerHTML = `<i class="dot"></i>${esc(modeText)}`;
      body.innerHTML =
        `<div class="v15-tls-panel"><strong>当前未开启 HTTPS</strong><p class="cell-muted" style="margin-top:6px;font-size:11.5px;line-height:1.6">服务端当前以明文 HTTP 运行。如需在局域网或公网启用加密传输，请配置内置自签名/自定义证书或在前置反向代理终止 TLS。</p></div>`;
      return;
    }
    if (tls.tls_mode === 'reverse_proxy') {
      badge.className = 'badge badge-blue';
      badge.innerHTML = `<i class="dot"></i>${esc(modeText)}`;
      body.innerHTML =
        `<div class="v15-tls-panel"><strong>TLS 由反向代理终止</strong><p class="cell-muted" style="margin-top:6px;font-size:11.5px;line-height:1.6">${esc(tls.reverse_proxy_note || '应用服务器本身不持有公网 TLS 私钥，请在反向代理（Nginx / Caddy / Traefik）侧核对证书主题、有效期与 SHA-256 指纹。')}</p></div>`;
      return;
    }
    const isExpired = tls.alert_level === 'expired';
    const isExpiring = tls.alert_level === 'expiring';
    badge.className = 'badge ' + (isExpired ? 'badge-danger' : isExpiring ? 'badge-amber' : 'badge-sage');
    badge.innerHTML = `<i class="dot"></i>${esc(modeText)}`;
    const sans = [].concat(tls.san_dns || [], tls.san_ip || []);
    const daysText = typeof tls.days_remaining === 'number'
      ? (tls.days_remaining < 0 ? `已过期 ${Math.abs(tls.days_remaining)} 天` : `剩余 ${tls.days_remaining} 天`)
      : '—';
    const alertHTML = isExpired
      ? `<div class="v15-tls-warn is-danger">${icon('alert')}<div><strong>证书已过期</strong>：请立即更换服务器证书并重启服务，不会静默回退 HTTP。</div></div>`
      : isExpiring
        ? `<div class="v15-tls-warn">${icon('alert')}<div><strong>证书即将过期（${esc(daysText)}）</strong>：请尽快续期或重新签发，避免客户端连接受阻。</div></div>`
        : '';
    const fp = tls.sha256_fingerprint || '';
    body.innerHTML =
      `<dl class="kv-grid">` +
      `<div class="kv-item"><dt>主题 (Subject)</dt><dd class="mono">${esc(tls.subject || '—')}</dd></div>` +
      `<div class="kv-item"><dt>签发者 (Issuer)</dt><dd class="mono">${esc(tls.issuer || '—')}</dd></div>` +
      `<div class="kv-item"><dt>SAN (DNS / IP)</dt><dd class="mono">${esc(sans.length ? sans.join(' · ') : '—')}</dd></div>` +
      `<div class="kv-item"><dt>有效期</dt><dd class="mono">${esc(fmtDateTime(tls.not_before))} ~ ${esc(fmtDateTime(tls.not_after))}（${esc(daysText)}）</dd></div>` +
      `</dl>` +
      `<div style="margin-top:10px"><div class="v15-tls-head"><span class="field-label" style="margin:0">SHA-256 指纹</span>` +
      (fp ? `<button class="btn btn-ghost btn-sm" type="button" data-action="v15-copy-tls-fp">${icon('copy')}复制指纹</button>` : '') +
      `</div><div class="v15-fingerprint">${esc(fp || '—')}</div></div>` +
      alertHTML;
  }

  async function loadBackups(opts = {}) {
    const canOperate = hasRole('platform_super', 'ops');
    const isSuper = hasRole('platform_super');
    const roBanner = $('#v15BackupReadonlyBanner');
    if (roBanner) roBanner.hidden = canOperate;
    if (!canOperate) {
      stopBackupPoll();
      ['#v15BackupNowBtn', '#v15TestDestBtn', '#v15EditDestBtn', '#v15KeyActionBtn', '#v15ExportCreateBtn'].forEach((s) => {
        const el = $(s);
        if (el) el.disabled = true;
      });
      if ($('#v15DestConfigKV')) $('#v15DestConfigKV').innerHTML = '';
      if ($('#backupTbody')) $('#backupTbody').innerHTML = emptyRow(6, '当前角色无权查看或操作备份');
      if ($('#v15MediaSyncBody')) $('#v15MediaSyncBody').innerHTML = '<p class="cell-muted">仅平台超级管理员与运维可查看媒体备份状态。</p>';
      if ($('#v15ExportList')) $('#v15ExportList').innerHTML = '<p class="cell-muted">无权限</p>';
      if ($('#v15RestoreGuide')) $('#v15RestoreGuide').innerHTML = '';
      return;
    }

    try {
      const [cfg, keySt, list, mediaSt, exportsRes] = await Promise.all([
        apiFetch('/api/v1/admin/system/backup-config'),
        apiFetch('/api/v1/admin/system/backup-key'),
        apiFetch('/api/v1/admin/system/backups?page=1&page_size=20'),
        apiFetch('/api/v1/admin/system/backups/media-sync'),
        apiFetch('/api/v1/admin/system/backup-exports?page=1&page_size=10'),
      ]);
      state.backupConfig = cfg;
      state.backupKeyStatus = keySt;
      state.backupData = list;
      state.backupMediaSync = mediaSt;
      state.backupExports = exportsRes;

      renderV15BackupConfig(cfg, list, mediaSt);
      renderV15BackupKey(keySt, isSuper);
      renderV15BackupArchives(list, keySt, isSuper);
      renderV15MediaSync(mediaSt, cfg, keySt);
      renderV15Exports(exportsRes, isSuper);
      renderV15RestoreGuide(cfg);

      const backupRunning = (list.items || []).some((b) => b.status === 'running');
      const mediaRunning = Boolean(mediaSt && mediaSt.latest_run && mediaSt.latest_run.status === 'running');
      const exportRunning = (exportsRes.items || []).some((x) => x.status === 'queued' || x.status === 'running');

      const nowBtn = $('#v15BackupNowBtn');
      if (nowBtn) {
        nowBtn.disabled = !keySt.configured || !cfg.destination_ready || backupRunning;
        nowBtn.title = !keySt.configured
          ? '请先设置备份加密密钥'
          : !cfg.destination_ready
            ? (cfg.not_ready_reason || '请先完善备份目的地与路径配置')
            : '';
      }

      if (backupRunning || mediaRunning || exportRunning) {
        scheduleBackupPoll();
      } else {
        stopBackupPoll();
      }
    } catch (err) {
      stopBackupPoll();
      if (!opts.silent) showToast(err.message, 'warn');
    }
  }

  function renderV15BackupConfig(cfg, list, mediaSt) {
    const isWebDAV = cfg.destination_type === 'webdav';
    $('#v15DestSubtitle').textContent = isWebDAV
      ? '通用 WebDAV（MKCOL / PUT / MOVE / PROPFIND / DELETE）'
      : '本地 / 挂载目录（支持跨挂载点独立绝对路径）';
    const badge = $('#v15DestReadyBadge');
    badge.className = 'badge ' + (cfg.destination_ready ? 'badge-sage' : 'badge-amber');
    badge.innerHTML = `<i class="dot"></i>${cfg.destination_ready ? '已就绪' : '待完善'}`;

    const connSummary = isWebDAV
      ? `${cfg.webdav_url || '未配置'} · 用户 ${cfg.webdav_username || '—'} · 密码${cfg.webdav_password_configured ? '已配置' : '未配置'} · ${cfg.webdav_skip_tls ? '已跳过证书校验' : '系统 TLS 校验'}`
      : '宿主机本地路径或挂载目录';
    const dbPathDisplay = isWebDAV ? (cfg.db_config_final_url || cfg.db_config_path || '—') : (cfg.db_config_path || '—');
    const mediaPathDisplay = isWebDAV ? (cfg.media_final_url || cfg.media_path || '—') : (cfg.media_path || '—');
    const lastSuccess = (list.items || []).find((b) => b.status === 'success' || b.status === 'partial');
    const kv = [
      ['目的地类型', isWebDAV ? '通用 WebDAV' : '本地 / 挂载目录'],
      ['连接摘要', connSummary],
      ['数据库与配置保存路径', dbPathDisplay],
      ['媒体保存路径', mediaPathDisplay],
      ['缩略图同步', cfg.sync_thumbnails ? '已开启（含 thumbnails/）' : '已关闭（默认仅同步 originals/）'],
      ['计划 / 保留', `${cfg.schedule_cron || '未启用定时'} · 保留 ${cfg.retention_keep || 14} 份（另保留每月首份）`],
      ['最近成功', lastSuccess ? fmtDateTime(lastSuccess.completed_at || lastSuccess.started_at) : '暂无'],
    ];
    if (!cfg.destination_ready && cfg.not_ready_reason) {
      kv.push(['未就绪原因', cfg.not_ready_reason]);
    }
    $('#v15DestConfigKV').innerHTML = kv
      .map(([k, v]) => `<div class="kv-item"><dt>${esc(k)}</dt><dd class="mono v15-path">${esc(v)}</dd></div>`)
      .join('');

    const runBox = $('#v15BackupRunProgress');
    const activeJob = (list.items || []).find((b) => b.status === 'running');
    const mediaRun = mediaSt && mediaSt.latest_run;
    if (activeJob || (mediaRun && mediaRun.status === 'running')) {
      const stepIdx = activeJob ? 1 : 3;
      const steps = [
        '生成数据库与配置压缩包',
        '扫描媒体变化',
        '上传新增或变化媒体',
        '校验并提交结果',
      ];
      runBox.hidden = false;
      runBox.innerHTML =
        `<div class="v15-step-grid">` +
        steps.map((label, i) => {
          const n = i + 1;
          const cls = n < stepIdx ? 'is-done' : n === stepIdx ? 'is-active' : '';
          return `<div class="v15-step ${cls}"><i>${n}</i><span>${esc(label)}</span></div>`;
        }).join('') +
        `</div>`;
    } else if (list.items && list.items[0] && (list.items[0].status === 'failed' || list.items[0].status === 'partial')) {
      const latest = list.items[0];
      runBox.hidden = false;
      runBox.innerHTML =
        `<div class="v15-tls-warn ${latest.status === 'failed' ? 'is-danger' : ''}">${icon('alert')}<div>` +
        `<strong>${latest.status === 'failed' ? '最近一次备份失败' : '最近一次备份部分成功'}</strong>` +
        `${latest.error_message ? `：${esc(latest.error_message)}` : ''}` +
        `</div></div>`;
    } else {
      runBox.hidden = true;
      runBox.innerHTML = '';
    }
  }

  function renderV15BackupKey(keySt, isSuper) {
    const badge = $('#v15KeyBadge');
    const box = $('#v15KeyStateBox');
    const btn = $('#v15KeyActionBtn');
    const configured = Boolean(keySt && keySt.configured);
    badge.className = 'badge ' + (configured ? 'badge-sage' : 'badge-amber');
    badge.innerHTML = `<i class="dot"></i>${configured ? '已设置' : '未设置'}`;
    box.classList.toggle('is-ok', configured);
    $('#v15KeyStateTitle').textContent = configured
      ? `已设置 · KeyID: ${keySt.key_id || '—'}${keySt.updated_at ? `（更新于 ${fmtDateTime(keySt.updated_at)}）` : ''}`
      : '尚未设置备份加密密钥（未设置前不可触发全量加密备份）';
    $('#v15KeyStateDesc').textContent = '密钥只由管理员在后台设置，不回显、不写入备份包与日志；指纹由带 server_id 盐的 KDF 派生 KeyID 生成。';
    if (btn) {
      btn.innerHTML = `${icon('lock')}${configured ? '更换密钥' : '设置密钥'}`;
      btn.disabled = !isSuper;
      btn.title = isSuper ? '' : '仅平台超级管理员可设置或更换加密密钥';
    }
  }

  function renderV15BackupArchives(list, keySt, isSuper) {
    const items = list.items || [];
    $('#backupCountBadge').textContent = `${list.total || 0} 个`;
    $('#backupNotice').textContent = '每次全量 · 压缩 · 加密（文件头记录派生 KeyID，不提供明文或数据库差异备份）。';
    if (!items.length) {
      const emptyMsg = keySt && !keySt.configured
        ? '尚未设置备份加密密钥，暂无加密归档'
        : '暂无数据库与配置归档';
      $('#backupTbody').innerHTML = emptyRow(6, emptyMsg);
      $('#backupFoot').textContent = '共 0 个归档';
      return;
    }
    const rows = items.map((b) => {
      const name = b.archive_filename || b.id;
      const canDownload = b.status === 'success' || b.status === 'partial';
      const dlBtn = canDownload
        ? `<button class="text-btn" data-action="backup-download" data-id="${esc(b.id)}" ${isSuper ? '' : 'disabled title="仅平台超管可下载归档"'}>下载</button>`
        : '';
      const delBtn = `<button class="text-btn" data-action="backup-delete" data-id="${esc(b.id)}" ${isSuper ? '' : 'disabled title="仅平台超管可删除归档"'}>删除</button>`;
      const st = b.status === 'success' ? 'healthy' : b.status === 'failed' ? 'down' : 'warning';
      return `<tr>` +
        `<td class="mono">${esc(name)}</td>` +
        `<td class="mono cell-muted">${esc(fmtDateTime(b.started_at))}</td>` +
        `<td class="mono">${esc(fmtBytes(b.size_bytes))}</td>` +
        `<td class="mono cell-muted">${esc(b.key_id || '—')}</td>` +
        `<td>${statusBadge(st)}${b.error_message ? `<div class="cell-muted" style="font-size:10.5px;margin-top:2px">${esc(b.error_message)}</div>` : ''}</td>` +
        `<td class="ops-actions">${dlBtn} ${delBtn}</td></tr>`;
    }).join('');
    $('#backupTbody').innerHTML = rows;
    $('#backupFoot').textContent = `共 ${list.total || 0} 个归档`;
  }

  function renderV15MediaSync(mediaSt, cfg, keySt) {
    const badge = $('#v15MediaSyncBadge');
    const body = $('#v15MediaSyncBody');
    const sub = $('#v15MediaSyncSubtitle');
    if (!mediaSt || mediaSt.storage_backend === 's3' || !mediaSt.media_sync_available) {
      badge.className = 'badge badge-blue';
      badge.innerHTML = '<i class="dot"></i>S3 容灾模式';
      if (sub) sub.textContent = '当前对象存储为 S3 兼容后端，媒体本体不由应用服务器中转同步。';
      body.innerHTML =
        `<div class="note-strip"><svg class="icon" aria-hidden="true"><use href="#i-info"></use></svg><div>` +
        `${esc(mediaSt && mediaSt.unavailable_reason ? mediaSt.unavailable_reason : '当前对象存储为 S3 兼容后端：数据库与配置归档已包含对象元数据清单，媒体本体不由应用服务器中转同步，请依赖 S3 版本 / 生命周期或外部备份。')}` +
        `</div></div>` +
        `<div class="v15-inline-actions"><button class="btn btn-soft btn-sm" type="button" disabled title="S3 模式下禁用应用服务器中转媒体同步">立即同步媒体（S3 模式禁用）</button></div>`;
      return;
    }

    const run = mediaSt.latest_run;
    const isRunning = Boolean(run && run.status === 'running');
    const hasFailed = Boolean(run && run.failed_count > 0);
    badge.className = 'badge ' + (isRunning ? 'badge-blue' : hasFailed ? 'badge-amber' : run && run.status === 'success' ? 'badge-sage' : 'badge-muted');
    badge.innerHTML = `<i class="dot"></i>${isRunning ? '同步中' : hasFailed ? `失败 ${run.failed_count} 项` : run ? '最近已同步' : '未运行'}`;
    if (sub) sub.textContent = cfg.sync_thumbnails
      ? '源目录 originals/ 与 thumbnails/ · 按相对路径 + 大小 + 修改时间 + 内容 SHA-256 增量上传。'
      : '默认仅同步 originals/ · 按相对路径 + 大小 + 修改时间 + 内容 SHA-256 增量上传。';

    const canSync = Boolean(keySt && keySt.configured && cfg && cfg.destination_ready && !isRunning);
    const failures = (run && run.failures) || [];
    const failedHTML = hasFailed
      ? `<details class="v15-failed-details" open><summary>失败文件清单（${failures.length || run.failed_count} 项）</summary>` +
        `<div class="v15-failed-list">` +
        (failures.length
          ? failures.map((f) => `<div class="v15-failed-row"><span class="mono">${esc(f.relative_path)}</span><span>${esc(f.status_code ? `HTTP ${f.status_code} · ` : '')}${esc(f.message)}</span></div>`).join('')
          : `<div class="v15-failed-row"><span>${esc(run.error_message || '部分文件上传失败')}</span><span>失败</span></div>`) +
        `</div></details>`
      : '';

    body.innerHTML =
      `<div class="v15-mini-metrics">` +
      `<div><strong>${esc(run ? run.added_count : 0)}</strong><span>新增</span></div>` +
      `<div><strong>${esc(run ? run.changed_count : 0)}</strong><span>变化</span></div>` +
      `<div><strong>${esc(run ? run.skipped_count : 0)}</strong><span>跳过未变化</span></div>` +
      `<div><strong>${esc(run ? run.failed_count : 0)}</strong><span>失败</span></div>` +
      `<div><strong>${esc(fmtBytes(run ? run.uploaded_bytes : 0))}</strong><span>本次上传</span></div>` +
      `</div>` +
      `<div class="note-strip" style="margin-top:10px"><svg class="icon" aria-hidden="true"><use href="#i-info"></use></svg><div>源文件删除不会自动删除备份目的地中的历史文件。${cfg.sync_thumbnails ? '当前已开启缩略图缓存同步。' : '缩略图缓存默认不同步（可由原图重建）。'}</div></div>` +
      failedHTML +
      `<div class="v15-inline-actions">` +
      `<button class="btn btn-soft btn-sm" type="button" data-action="v15-media-sync" ${canSync ? '' : 'disabled'} title="${canSync ? '' : '需先设置密钥并确保目的地就绪'}">${icon('activity')}${isRunning ? '同步中…' : '立即同步媒体'}</button>` +
      (hasFailed && !isRunning ? `<button class="btn btn-ghost btn-sm" type="button" data-action="v15-retry-failed">仅重试失败项</button>` : '') +
      `</div>`;
  }

  function renderV15Exports(exportsRes, isSuper) {
    const items = (exportsRes && exportsRes.items) || [];
    $('#v15ExportCountBadge').textContent = `${(exportsRes && exportsRes.total) || items.length} 个`;
    const box = $('#v15ExportList');
    if (!items.length) {
      box.innerHTML = '<div class="note-strip"><svg class="icon" aria-hidden="true"><use href="#i-info"></use></svg><div>暂无完整归档导出任务。导出不会阻塞日常写入，也不包含缩略图。</div></div>';
      return;
    }
    box.innerHTML = items.map((j) => {
      const locLabel = j.output_location === 'destination' ? '备份目的地子目录' : '宿主机导出目录';
      if (j.status === 'queued' || j.status === 'running') {
        const pct = j.total_objects > 0 ? Math.min(100, Math.round((j.done_objects / j.total_objects) * 100)) : 0;
        return `<div class="v15-export-progress">` +
          `<div class="ep-top"><span>${j.status === 'queued' ? '排队中…' : '正在生成完整归档…'}（${esc(locLabel)}）</span><span class="mono">${j.total_objects > 0 ? `${pct}%` : '计算中'}</span></div>` +
          `<div class="meter" style="margin-top:8px"><i style="width:${pct}%"></i></div>` +
          `<div class="ep-meta"><span>已处理 ${esc(j.done_objects)} / ${esc(j.total_objects)} 个对象 · 已写 ${esc(fmtBytes(j.bytes_written))}</span>` +
          `<button class="text-btn" type="button" data-action="v15-export-cancel" data-id="${esc(j.id)}">取消导出</button></div></div>`;
      }
      if (j.status === 'success') {
        return `<div class="v15-export-progress">` +
          `<div class="ep-top"><span>导出完成 · ${esc(locLabel)}</span><span class="mono">${esc(fmtBytes(j.bytes_written))}</span></div>` +
          `<div class="ep-meta"><span class="mono" style="overflow-wrap:anywhere">${esc(j.output_path || '—')}</span></div>` +
          `<div class="ep-meta"><span>${j.expires_at ? `到期自动清理：${esc(fmtDateTime(j.expires_at))}` : `完成于 ${esc(fmtDateTime(j.completed_at || j.started_at))}`}</span>` +
          `<span class="ops-actions">` +
          `<button class="text-btn" type="button" data-action="v15-export-download" data-id="${esc(j.id)}" ${isSuper ? '' : 'disabled title="仅平台超管可下载"'}>下载</button>` +
          `<button class="text-btn" type="button" data-action="v15-export-delete" data-id="${esc(j.id)}" ${isSuper ? '' : 'disabled title="仅平台超管可删除"'}>删除释放空间</button>` +
          `</span></div></div>`;
      }
      return `<div class="v15-export-progress">` +
        `<div class="ep-top"><span>${j.status === 'cancelled' ? '已取消' : '导出失败'} · ${esc(locLabel)}</span>` +
        `<button class="text-btn" type="button" data-action="v15-export-delete" data-id="${esc(j.id)}" ${isSuper ? '' : 'disabled'}>删除</button></div>` +
        `${j.error_message ? `<div class="ep-meta"><span style="color:var(--danger)">${esc(j.error_message)}</span></div>` : ''}</div>`;
    }).join('');
  }

  function renderV15RestoreGuide(cfg) {
    const box = $('#v15RestoreGuide');
    if (!box) return;
    if (cfg && cfg.destination_type === 'webdav') {
      box.innerHTML =
        `<div class="note-strip is-warn"><svg class="icon" aria-hidden="true"><use href="#i-alert"></use></svg><div>当前备份目的地为 <strong>通用 WebDAV</strong>：请先使用 rclone / WebDAV 挂载或同步工具，将远端归档文件与媒体目录拉取到宿主机本地目录，再执行下方离线恢复 CLI（切勿直接传入远端 WebDAV 相对路径）。</div></div>` +
        `<pre class="v15-path-tree v15-cli"># 1. 停止服务并将 WebDAV 归档与媒体同步到宿主机本地，例如 /mnt/local-restore\n` +
        `# 2. 执行离线恢复（按归档头 KeyID 校验密钥、server_id、数据库完整性与 SHA-256）：\n` +
        `dear-baby restore \\\n  --backup /mnt/local-restore/db-config-YYYYMMDD-HHMMSS.tar.gz.enc \\\n  --media /mnt/local-restore/media \\\n  --config /etc/dear-baby/config.json</pre>`;
    } else {
      const dbDir = (cfg && cfg.db_config_path) ? cfg.db_config_path.replace(/\/+$/, '') : '/mnt/backup/db-config';
      const mediaDir = (cfg && cfg.media_path) ? cfg.media_path.replace(/\/+$/, '') : '/mnt/backup/media';
      box.innerHTML =
        `<pre class="v15-path-tree v15-cli"># 停止服务后在宿主机执行离线恢复（按归档头 KeyID 校验密钥、server_id、数据库完整性与 SHA-256）：\n` +
        `dear-baby restore \\\n  --backup ${esc(dbDir)}/db-config-YYYYMMDD-HHMMSS.tar.gz.enc \\\n  --media ${esc(mediaDir)} \\\n  --config /etc/dear-baby/config.json</pre>`;
    }
  }

  function joinWebDAVPreview(base, sub) {
    const b = String(base || '').trim().replace(/\/+$/, '');
    const s = String(sub || '').trim().replace(/^\/+/, '').replace(/\/+$/, '');
    if (!b) return s ? `<请填写 WebDAV 地址>/${s}` : '<请填写 WebDAV 地址>';
    return s ? `${b}/${s}` : b;
  }

  function validateV15DestDraft(draft, pwdConfigured) {
    const norm = (p) => String(p || '').trim().replace(/\/+$/, '');
    const dbPath = norm(draft.db_config_path);
    const mediaPath = norm(draft.media_path);
    if (!dbPath || !mediaPath) return '数据库与配置保存路径、媒体保存路径均为必填项';
    if (dbPath.includes('..') || mediaPath.includes('..')) return '保存路径不得包含 ".." 路径遍历';
    if (dbPath === mediaPath || dbPath.startsWith(mediaPath + '/') || mediaPath.startsWith(dbPath + '/')) {
      return '两条保存路径不能相同或互相包含';
    }
    if (draft.destination_type === 'local_mount') {
      if (!dbPath.startsWith('/') || !mediaPath.startsWith('/')) {
        return '本地 / 挂载目录模式下，两条路径必须为宿主机绝对路径（以 / 开头）';
      }
      const forbidden = ['/data/media', '/data/incoming'];
      if (forbidden.some((f) => dbPath === f || mediaPath === f)) {
        return '本地保存路径不得与 DATA_DIR / media / incoming 重叠';
      }
    } else {
      if (!String(draft.webdav_url || '').trim()) return '请填写 WebDAV 基础地址';
      if (!pwdConfigured && !String(draft.webdav_password || '').trim()) {
        return '首次配置 WebDAV 或未保存密码时，密码为必填项';
      }
    }
    return '';
  }

  function openV15DestModal() {
    const cur = state.backupConfig || {};
    const drafts = {
      local_mount: {
        db_config_path: cur.destination_type === 'local_mount' ? (cur.db_config_path || '') : '',
        media_path: cur.destination_type === 'local_mount' ? (cur.media_path || '') : '',
      },
      webdav: {
        webdav_url: cur.webdav_url || '',
        webdav_username: cur.webdav_username || '',
        webdav_password: '',
        db_config_path: cur.destination_type === 'webdav' ? (cur.db_config_path || 'config-backups') : 'config-backups',
        media_path: cur.destination_type === 'webdav' ? (cur.media_path || 'media') : 'media',
        webdav_skip_tls: Boolean(cur.webdav_skip_tls),
      },
    };
    let activeType = cur.destination_type === 'webdav' ? 'webdav' : 'local_mount';
    const origSkipTLS = Boolean(cur.webdav_skip_tls);

    const bodyHTML =
      `<form id="v15DestForm" class="v15-dest-grid">` +
      `<div class="field span-2"><label class="field-label">目的地类型<span class="req">*</span></label>` +
      `<select class="select" name="destination_type" id="v15DestType">` +
      `<option value="local_mount" ${activeType === 'local_mount' ? 'selected' : ''}>本地 / 挂载目录</option>` +
      `<option value="webdav" ${activeType === 'webdav' ? 'selected' : ''}>通用 WebDAV</option>` +
      `</select></div>` +
      `<div class="field span-2" data-webdav-only><label class="field-label">WebDAV 基础地址<span class="req">*</span></label><input class="input mono" name="webdav_url" id="v15WebdavUrl" type="url" placeholder="https://nas.home/dav/dear-baby" value="${esc(drafts.webdav.webdav_url)}" /></div>` +
      `<div class="field" data-webdav-only><label class="field-label">用户名</label><input class="input" name="webdav_username" id="v15WebdavUser" type="text" value="${esc(drafts.webdav.webdav_username)}" /></div>` +
      `<div class="field" data-webdav-only><label class="field-label">密码${cur.webdav_password_configured ? '（已保存，留空沿用）' : '<span class="req">*</span>'}</label><input class="input" name="webdav_password" id="v15WebdavPass" type="password" autocomplete="new-password" placeholder="${cur.webdav_password_configured ? '已配置 · 留空保持不变' : '请输入 WebDAV 密码'}" /></div>` +
      `<div class="field"><label class="field-label">数据库与配置保存路径<span class="req">*</span></label><input class="input mono" name="db_config_path" id="v15DbPath" type="text" required /></div>` +
      `<div class="field"><label class="field-label">媒体保存路径<span class="req">*</span></label><input class="input mono" name="media_path" id="v15MediaPath" type="text" required /></div>` +
      `<div class="span-2" data-webdav-only><div class="v15-url-preview" id="v15UrlPreview"></div></div>` +
      `<div class="field span-2" data-webdav-only><label class="check-line"><input type="checkbox" name="webdav_skip_tls" id="v15SkipTls" ${drafts.webdav.webdav_skip_tls ? 'checked' : ''} /><span>跳过该 WebDAV 的证书校验（仅对该目标生效，开启需二次验密）</span></label></div>` +
      `<div class="field span-2"><label class="check-line"><input type="checkbox" name="sync_thumbnails" id="v15SyncThumbs" ${cur.sync_thumbnails ? 'checked' : ''} /><span>同时同步缩略图缓存（默认关闭）· 缩略图可由原图重建，关闭可显著减少请求数。</span></label></div>` +
      `<div class="field"><label class="field-label">定时计划（5 段 Cron，留空关闭）</label><input class="input mono" name="schedule_cron" id="v15ScheduleCron" type="text" placeholder="0 3 * * *" value="${esc(cur.schedule_cron || '')}" /></div>` +
      `<div class="field"><label class="field-label">数据库与配置保留份数</label><input class="input mono" name="retention_keep" id="v15RetentionKeep" type="number" min="1" max="365" value="${esc(cur.retention_keep || 14)}" /></div>` +
      `<div class="note-strip span-2"><svg class="icon" aria-hidden="true"><use href="#i-info"></use></svg><div>两条保存路径不能相同或互相包含，且本地路径不能与 DATA_DIR 重叠。</div></div>` +
      `<div class="inline-error span-2" id="modalErr" hidden></div>` +
      `</form>`;

    const footHTML =
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>` +
      `<button class="btn btn-soft" type="button" id="v15ModalTestBtn">测试连接 / 写入</button>` +
      `<button class="btn btn-primary" type="submit" form="v15DestForm">保存配置</button>`;

    openModal('编辑备份配置', '配置目的地类型、两条独立保存路径、缩略图同步与保留策略', bodyHTML, footHTML);

    const syncUI = () => {
      const isWD = activeType === 'webdav';
      $$('[data-webdav-only]').forEach((el) => { el.hidden = !isWD; });
      $('#v15DbPath').value = drafts[activeType].db_config_path;
      $('#v15MediaPath').value = drafts[activeType].media_path;
      $('#v15DbPath').placeholder = isWD ? 'config-backups' : '/mnt/backup/db-config';
      $('#v15MediaPath').placeholder = isWD ? 'media' : '/mnt/backup/media';
      updatePreview();
    };
    const updatePreview = () => {
      const box = $('#v15UrlPreview');
      if (!box || activeType !== 'webdav') return;
      const base = $('#v15WebdavUrl').value;
      box.textContent =
        `数据库与配置最终 URL：${joinWebDAVPreview(base, $('#v15DbPath').value)}\n` +
        `媒体最终 URL：        ${joinWebDAVPreview(base, $('#v15MediaPath').value)}`;
    };
    const readDraft = () => {
      const isWD = activeType === 'webdav';
      const req = {
        destination_type: activeType,
        db_config_path: $('#v15DbPath').value.trim().replace(/\/+$/, ''),
        media_path: $('#v15MediaPath').value.trim().replace(/\/+$/, ''),
        sync_thumbnails: $('#v15SyncThumbs').checked,
        schedule_cron: $('#v15ScheduleCron').value.trim() || null,
        retention_keep: Number($('#v15RetentionKeep').value) || 14,
        enabled: true,
      };
      if (isWD) {
        req.webdav_url = $('#v15WebdavUrl').value.trim();
        req.webdav_username = $('#v15WebdavUser').value.trim() || null;
        const pwd = $('#v15WebdavPass').value;
        if (pwd) req.webdav_password = pwd;
        req.webdav_skip_tls = $('#v15SkipTls').checked;
      }
      return req;
    };

    $('#v15DestType').addEventListener('change', (e) => {
      drafts[activeType].db_config_path = $('#v15DbPath').value;
      drafts[activeType].media_path = $('#v15MediaPath').value;
      activeType = e.target.value;
      syncUI();
    });
    ['#v15WebdavUrl', '#v15DbPath', '#v15MediaPath'].forEach((s) => $(s)?.addEventListener('input', updatePreview));
    syncUI();

    $('#v15ModalTestBtn').addEventListener('click', async () => {
      const req = readDraft();
      const errMsg = validateV15DestDraft(req, cur.webdav_password_configured);
      if (errMsg) {
        $('#modalErr').textContent = errMsg;
        $('#modalErr').hidden = false;
        return;
      }
      $('#modalErr').hidden = true;
      try {
        const res = await apiFetch('/api/v1/admin/system/backup-config/test', { method: 'POST', body: req });
        showToast(res.ok ? '连接与写入测试通过' : '连接测试未通过，请查看检查详情', res.ok ? 'ok' : 'warn');
        renderV15DestTestResult(res);
      } catch (err) {
        $('#modalErr').textContent = err.message;
        $('#modalErr').hidden = false;
      }
    });

    $('#v15DestForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const req = readDraft();
      const errMsg = validateV15DestDraft(req, cur.webdav_password_configured);
      if (errMsg) {
        $('#modalErr').textContent = errMsg;
        $('#modalErr').hidden = false;
        return;
      }
      const enablingSkipTLS = req.destination_type === 'webdav' && req.webdav_skip_tls && !origSkipTLS;
      if (enablingSkipTLS) {
        closeModal();
        return openSensitiveModal({
          title: '确认开启跳过 WebDAV 证书校验',
          subtitle: '仅对该 WebDAV 目标生效，将降低传输链路校验强度',
          warnText: '开启后将跳过该 WebDAV 服务器的 TLS 证书校验。请确认该目标位于受控内网，并输入当前管理员密码完成二次验密。',
          submitLabel: '验证并保存',
          onSubmit: async ({ reason, admin_password, ack }) => {
            await apiFetch('/api/v1/admin/system/backup-config', {
              method: 'PUT',
              body: Object.assign({}, req, { reason, admin_password, ack }),
            });
            showToast('备份配置已保存');
            await loadBackups();
          },
        });
      }
      try {
        await apiFetch('/api/v1/admin/system/backup-config', { method: 'PUT', body: req });
        closeModal();
        showToast('备份配置已保存');
        await loadBackups();
      } catch (err) {
        $('#modalErr').textContent = err.message;
        $('#modalErr').hidden = false;
      }
    });
  }

  function renderV15DestTestResult(res) {
    const box = $('#v15DestTestResult');
    if (!box || !res) return;
    box.hidden = false;
    const checks = res.checks || [];
    box.innerHTML =
      `<div class="v15-check-list">` +
      checks.map((c) => {
        const b = c.status === 'ok' ? badgeHTML('sage', '通过') : c.status === 'failed' ? badgeHTML('danger', '失败') : badgeHTML('muted', '跳过');
        return `<div class="v15-check-row"><span><strong>${esc(c.name)}</strong> · ${esc(c.detail)}</span>${b}</div>`;
      }).join('') +
      `</div>`;
  }

  function openV15KeyModal() {
    const configured = Boolean(state.backupKeyStatus && state.backupKeyStatus.configured);
    let mode = 'generate';
    let generatedPlaintext = '';

    const bodyHTML =
      `<div class="v15-key-modes">` +
      `<button type="button" class="v15-key-mode is-active" data-key-mode="generate"><strong>随机生成高强度密钥（推荐）</strong><span>一次性明文展示、复制与下载 .key 文件</span></button>` +
      `<button type="button" class="v15-key-mode" data-key-mode="manual"><strong>手动输入 / 导入 .key 文件</strong><span>至少 16 位字符，带确认输入</span></button>` +
      `</div>` +
      `<form id="v15KeyForm" class="guard-form">` +
      `<div id="v15KeyManualFields" hidden>` +
      `<div class="field"><label class="field-label">备份加密密钥（≥16 位）<span class="req">*</span></label>` +
      `<div style="display:flex;gap:8px"><input class="input mono" id="v15KeyInput" name="backup_key" type="password" minlength="16" autocomplete="new-password" placeholder="请输入至少 16 位高强度密钥" /><button class="btn btn-ghost btn-sm" type="button" id="v15ToggleKeyVis">显示</button></div></div>` +
      `<div class="field" style="margin-top:8px"><label class="field-label">确认密钥<span class="req">*</span></label><input class="input mono" id="v15KeyConfirm" type="password" autocomplete="new-password" placeholder="再次输入以确认" /></div>` +
      `<div class="field" style="margin-top:8px"><label class="field-label">或从本地 .key 文件导入</label><input class="input" id="v15KeyFile" type="file" accept=".key,.txt" /></div>` +
      `</div>` +
      `<div class="field"><label class="field-label">操作原因<span class="req">*</span></label><input class="input" name="reason" required minlength="4" maxlength="300" value="${configured ? '更换备份加密密钥' : '初始化备份加密密钥'}" /></div>` +
      `<div class="field"><label class="field-label">当前管理员登录密码<span class="req">*</span></label><input class="input" name="admin_password" type="password" required placeholder="重新输入当前管理员密码完成二次验密" /></div>` +
      `<label class="check-line"><input type="checkbox" name="ack" required /><span>我已了解密钥丢失不可恢复；更换密钥后旧归档仍需旧密钥解密</span></label>` +
      `<div class="inline-error" id="modalErr" hidden></div>` +
      `</form>` +
      `<div id="v15KeyRevealWrap" hidden></div>`;

    const footHTML =
      `<button class="btn btn-ghost" type="button" id="v15KeyCloseBtn">关闭</button>` +
      `<button class="btn btn-primary" type="submit" form="v15KeyForm" id="v15KeySubmitBtn">${configured ? '验证并生成新密钥' : '验证并生成密钥'}</button>`;

    openModal(configured ? '更换备份加密密钥' : '设置备份加密密钥', '密钥由带 server_id 盐的 KDF 派生 KeyID，永不回显或写日志', bodyHTML, footHTML);

    const clearPlaintextAndClose = () => {
      generatedPlaintext = '';
      const wrap = $('#v15KeyRevealWrap');
      if (wrap) wrap.innerHTML = '';
      closeModal(true);
    };

    $('#v15KeyCloseBtn').addEventListener('click', () => {
      if (generatedPlaintext && !($('#v15KeySavedAck') && $('#v15KeySavedAck').checked)) {
        $('#modalErr').textContent = '请先复制或下载 .key 文件，并勾选“我已离线保存该密钥”后再关闭';
        $('#modalErr').hidden = false;
        return;
      }
      clearPlaintextAndClose();
    });

    $$('[data-key-mode]').forEach((btn) => {
      btn.addEventListener('click', () => {
        if (generatedPlaintext) return;
        mode = btn.dataset.keyMode;
        $$('[data-key-mode]').forEach((b) => b.classList.toggle('is-active', b.dataset.keyMode === mode));
        $('#v15KeyManualFields').hidden = mode !== 'manual';
        $('#v15KeySubmitBtn').textContent = mode === 'generate'
          ? (configured ? '验证并生成新密钥' : '验证并生成密钥')
          : (configured ? '验证并更换密钥' : '验证并保存密钥');
      });
    });

    $('#v15ToggleKeyVis').addEventListener('click', () => {
      const inp = $('#v15KeyInput');
      const show = inp.type === 'password';
      inp.type = show ? 'text' : 'password';
      $('#v15KeyConfirm').type = show ? 'text' : 'password';
      $('#v15ToggleKeyVis').textContent = show ? '隐藏' : '显示';
    });

    $('#v15KeyFile').addEventListener('change', async (e) => {
      const file = e.target.files && e.target.files[0];
      if (!file) return;
      const text = (await file.text()).trim();
      $('#v15KeyInput').value = text;
      $('#v15KeyConfirm').value = text;
    });

    $('#v15KeyForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      $('#modalErr').hidden = true;
      const fd = new FormData(e.target);
      const reason = String(fd.get('reason') || '').trim();
      const admin_password = String(fd.get('admin_password') || '');
      const ack = Boolean(fd.get('ack'));

      if (mode === 'manual') {
        const keyVal = $('#v15KeyInput').value.trim();
        const confirmVal = $('#v15KeyConfirm').value.trim();
        if (keyVal.length < 16) {
          $('#modalErr').textContent = '备份加密密钥长度至少为 16 位';
          $('#modalErr').hidden = false;
          return;
        }
        if (keyVal !== confirmVal) {
          $('#modalErr').textContent = '两次输入的密钥不一致';
          $('#modalErr').hidden = false;
          return;
        }
        try {
          await apiFetch('/api/v1/admin/system/backup-key', {
            method: 'POST',
            body: { backup_key: keyVal, reason, admin_password, ack },
          });
          $('#v15KeyInput').value = '';
          $('#v15KeyConfirm').value = '';
          clearPlaintextAndClose();
          showToast('备份加密密钥已保存');
          await loadBackups();
        } catch (err) {
          $('#modalErr').textContent = err.message;
          $('#modalErr').hidden = false;
        }
        return;
      }

      try {
        const res = await apiFetch('/api/v1/admin/system/backup-key/generate', {
          method: 'POST',
          body: { reason, admin_password, ack },
        });
        generatedPlaintext = res.backup_key || '';
        $('#v15KeyForm').hidden = true;
        $('#v15KeySubmitBtn').hidden = true;
        const wrap = $('#v15KeyRevealWrap');
        wrap.hidden = false;
        wrap.innerHTML =
          `<div class="v15-key-reveal">` +
          `<div class="kr-label">一次性明文密钥（关闭后永不再回显） · KeyID: ${esc(res.key_id || '—')}</div>` +
          `<code>${esc(generatedPlaintext)}</code>` +
          `<div class="kr-actions">` +
          `<button class="btn btn-ghost btn-sm" type="button" id="v15CopyGenKey">${icon('copy')}复制密钥</button>` +
          `<button class="btn btn-ghost btn-sm" type="button" id="v15DlGenKey">${icon('download')}下载 .key 文件</button>` +
          `</div></div>` +
          `<label class="check-line" style="margin-top:12px"><input type="checkbox" id="v15KeySavedAck" /><span>我已离线保存该密钥（复制或下载 .key 文件）</span></label>`;
        $('#v15CopyGenKey').addEventListener('click', () => copyText(generatedPlaintext, '密钥已复制，请妥善离线保存'));
        $('#v15DlGenKey').addEventListener('click', () => {
          const blob = new Blob([generatedPlaintext + '\n'], { type: 'text/plain;charset=utf-8' });
          const url = URL.createObjectURL(blob);
          const a = document.createElement('a');
          a.href = url;
          a.download = `dear-baby-backup-${(res.key_id || 'key').replace(/[^a-zA-Z0-9_-]/g, '')}.key`;
          document.body.appendChild(a);
          a.click();
          a.remove();
          URL.revokeObjectURL(url);
        });
        showToast('已生成并启用新的备份加密密钥');
        await loadBackups();
      } catch (err) {
        $('#modalErr').textContent = err.message;
        $('#modalErr').hidden = false;
      }
    });
  }

  async function loadReleases() {
    try {
      const d = await apiFetch('/api/v1/admin/system/app-releases');
      const pol = d.policy || {};
      $('#releaseMinVersion').value = pol.min_supported_version || '1.3.0';
      $('#releaseRetention').value = String(pol.retention || 5);
      $('#releaseIosUrl').value = pol.ios_store_url || '';
      $('#releaseDownloadEnabled').checked = pol.download_enabled !== false;
      const items = d.items || [];
      $('#releaseCountBadge').textContent = `${items.length} 个`;
      const canWrite = hasRole('platform_super', 'ops');
      $('#releaseTbody').innerHTML = items.map((r) => {
        const badge = r.is_current
          ? '<span class="badge badge-sage">当前</span>'
          : '<span class="badge badge-muted">历史</span>';
        const actions = !canWrite || r.is_current
          ? ''
          : `<button class="text-btn" type="button" data-action="release-publish" data-id="${esc(r.id)}">设为当前</button>
             <button class="text-btn" type="button" data-action="release-delete" data-id="${esc(r.id)}">删除</button>`;
        const external = r.external_url
          ? ` <a class="text-btn" href="${esc(r.external_url)}" target="_blank" rel="noopener noreferrer">链接</a>`
          : '';
        return `<tr>
          <td>${badge}</td>
          <td>${esc(r.platform)}${external}</td>
          <td class="mono">${esc(r.version)}</td>
          <td class="mono">${esc(r.build_number)}</td>
          <td>${esc(fmtBytes(r.size_bytes))}</td>
          <td class="mono truncate">${esc((r.sha256 || '').slice(0, 12))}</td>
          <td>${esc(fmtDateTime(r.created_at))}</td>
          <td>${actions}</td>
        </tr>`;
      }).join('') || emptyRow(8, '暂无发布记录');
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  function openReleaseUploadModal() {
    openModal(
      '上传 App 发布',
      'Android 上传 APK；iOS 仅登记商店链接',
      `<form id="releaseUploadForm" class="form-grid" style="grid-template-columns:repeat(2,minmax(0,1fr));gap:10px">
        <div class="field"><label class="field-label">平台</label><select class="select" name="platform" id="releasePlatform"><option value="android">Android</option><option value="ios">iOS</option></select></div>
        <div class="field"><label class="field-label">版本 (x.y.z)</label><input class="input mono" name="version" required placeholder="1.3.1" /></div>
        <div class="field"><label class="field-label">Build number</label><input class="input mono" name="build_number" type="number" min="1" required /></div>
        <div class="field"><label class="field-label">更新说明</label><input class="input" name="release_notes" maxlength="2000" /></div>
        <div class="field" style="grid-column:1/-1"><label class="field-label">Android APK（≤300MB）</label><input class="input" type="file" name="file" id="releaseFile" accept=".apk,application/vnd.android.package-archive" /></div>
        <div class="field" style="grid-column:1/-1"><label class="field-label">iOS 商店链接</label><input class="input" name="external_url" id="releaseExternalUrl" placeholder="https://testflight.apple.com/..." /></div>
        <div class="inline-error" id="modalErr" hidden style="grid-column:1/-1"></div>
      </form>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>
       <button class="btn btn-primary" type="submit" form="releaseUploadForm">上传</button>`,
    );
    const form = $('#releaseUploadForm');
    const sync = () => {
      const android = $('#releasePlatform').value === 'android';
      $('#releaseFile').disabled = !android;
      $('#releaseExternalUrl').disabled = android;
    };
    $('#releasePlatform').addEventListener('change', sync);
    sync();
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      const errEl = $('#modalErr');
      errEl.hidden = true;
      try {
        await apiFetch('/api/v1/admin/system/app-releases', { method: 'POST', body: new FormData(form) });
        closeModal();
        showToast('发布记录已上传');
        loadReleases();
      } catch (err) {
        errEl.textContent = err.message || '上传失败';
        errEl.hidden = false;
      }
    });
  }

  function saveReleasePolicy() {
    const retention = Number($('#releaseRetention').value);
    if (!Number.isInteger(retention) || retention < 1 || retention > 20) {
      showToast('保留版本数需为 1–20', 'warn');
      return;
    }
    openSensitiveModal({
      title: '保存升级策略',
      subtitle: '影响全部客户端连接与升级判断',
      warnText: '调高最低兼容版本会阻断旧客户端；变更将记入审计日志。',
      submitLabel: '保存策略',
      onSubmit: async ({ reason, admin_password, ack }) => {
        await apiFetch('/api/v1/admin/system/app-releases/policy', {
          method: 'PUT',
          body: {
            reason, admin_password, ack,
            min_supported_version: $('#releaseMinVersion').value.trim(),
            download_enabled: $('#releaseDownloadEnabled').checked,
            ios_store_url: $('#releaseIosUrl').value.trim(),
            retention,
          },
        });
        showToast('升级策略已保存');
        loadReleases();
      },
    });
  }

  function publishRelease(id) {
    openSensitiveModal({
      title: '切换当前版本',
      subtitle: '发布或回滚到该安装包',
      warnText: '切换后新连接客户端将收到该版本；回滚不会删除较新版本。',
      submitLabel: '确认切换',
      onSubmit: async ({ reason, admin_password, ack }) => {
        await apiFetch(`/api/v1/admin/system/app-releases/${encodeURIComponent(id)}/publish`, {
          method: 'POST', body: { reason, admin_password, ack },
        });
        showToast('当前版本已切换');
        loadReleases();
      },
    });
  }

  function deleteRelease(id) {
    openSensitiveModal({
      title: '删除历史安装包',
      subtitle: '软删除并清理存储对象',
      warnText: '当前版本不可删除；删除后无法恢复该历史包。',
      submitLabel: '确认删除',
      onSubmit: async ({ reason, admin_password, ack }) => {
        await apiFetch(`/api/v1/admin/system/app-releases/${encodeURIComponent(id)}/delete`, {
          method: 'POST', body: { reason, admin_password, ack },
        });
        showToast('历史安装包已删除');
        loadReleases();
      },
    });
  }

  async function loadMessaging() {
    if (!hasRole('platform_super', 'ops')) {
      $('#msgSmtpKV').innerHTML = '<div class="kv-item"><dt>权限提示</dt><dd>仅平台超管或运维可查看发信通道</dd></div>';
      return;
    }
    try {
      const data = await apiFetch(`/api/v1/admin/messaging?logs_page=${state.msgData.page}&logs_page_size=${state.msgData.pageSize}`);
      state.msgData.data = data;
      const smtp = data.smtp;
      const sms = data.sms;
      $('#msgSmtpBadge').className = 'badge ' + (smtp.configured ? 'badge-sage' : 'badge-amber');
      $('#msgSmtpBadge').innerHTML = `<i class="dot"></i>${smtp.configured ? '已配置' : '未配置密钥（测试模式）'}`;
      $('#msgSmtpKV').innerHTML =
        `<div class="kv-item"><dt>SMTP 主机</dt><dd class="mono">${esc(smtp.host)}:${smtp.port}</dd></div>` +
        `<div class="kv-item"><dt>加密方式</dt><dd class="mono">${esc(smtp.encryption)}</dd></div>` +
        `<div class="kv-item"><dt>发件邮箱</dt><dd class="mono">${esc(smtp.sender_email)}</dd></div>` +
        `<div class="kv-item"><dt>发件名称</dt><dd>${esc(smtp.sender_name)}</dd></div>` +
        `<div class="kv-item"><dt>认证账号</dt><dd class="mono">${esc(smtp.username || '—')}</dd></div>` +
        `<div class="kv-item"><dt>通道密码</dt><dd><span class="secret">${icon('lock')}${esc(secretSourceLabel(smtp.secret_source, smtp.configured))}</span></dd></div>`;

      $('#msgSmsBadge').className = 'badge ' + (sms.configured ? 'badge-sage' : 'badge-amber');
      $('#msgSmsBadge').innerHTML = `<i class="dot"></i>${sms.configured ? '已配置' : '未配置密钥'}`;
      $('#msgSmsKV').innerHTML =
        `<div class="kv-item"><dt>服务商</dt><dd class="mono">${esc(sms.provider)}</dd></div>` +
        `<div class="kv-item"><dt>短信签名</dt><dd>${esc(sms.sign_name)}</dd></div>` +
        `<div class="kv-item"><dt>模板编码</dt><dd class="mono">${esc(sms.template_code)}</dd></div>` +
        `<div class="kv-item"><dt>Region / Endpoint</dt><dd class="mono">${esc(sms.endpoint || sms.region || '默认官方网关')}</dd></div>` +
        `<div class="kv-item"><dt>AccessKey ID</dt><dd class="mono">${esc(sms.access_key_masked || '未配置')}</dd></div>` +
        `<div class="kv-item"><dt>AccessKey Secret</dt><dd><span class="secret">${icon('lock')}${esc(secretSourceLabel(sms.secret_source, sms.configured))}</span></dd></div>`;

      const st = data.stats_24h;
      $('#msgStatsGrid').innerHTML =
        `<div class="stat-mini"><strong>${st.email_sent}</strong><span>24h 邮件成功</span></div>` +
        `<div class="stat-mini"><strong>${st.email_failed}</strong><span>24h 邮件失败</span></div>` +
        `<div class="stat-mini"><strong>${st.sms_sent}</strong><span>24h 短信发送</span></div>` +
        `<div class="stat-mini"><strong>${st.avg_latency_ms} ms</strong><span>平均耗时</span></div>`;
      const totalSend = st.email_sent + st.email_failed;
      const rate = totalSend ? Math.round((st.email_sent / totalSend) * 100) : 100;
      $('#msgDeliveryBar').style.width = `${rate}%`;
      $('#msgStatsMeter').innerHTML = `<span>24h 送达率 ${rate}%</span><span>共 ${data.recent_logs_total} 条历史日志</span>`;

      const logs = data.recent_logs || [];
      $('#msgLogTbody').innerHTML = logs.length
        ? logs
            .map(
              (l) =>
                `<tr><td class="cell-muted mono">${fmtDateTime(l.created_at)}</td>` +
                `<td>${l.channel === 'email' ? '邮件' : '短信'}</td>` +
                `<td class="mono">${esc(l.recipient_masked)}</td>` +
                `<td class="mono cell-muted">${esc(l.template_code)}</td>` +
                `<td>${statusBadge(l.status)}</td>` +
                `<td class="cell-muted mono">${l.latency_ms != null ? `${l.latency_ms} ms` : '—'}</td></tr>`,
            )
            .join('')
        : emptyRow(6, '暂无发送记录');
      $('#msgLogFoot').textContent = `共 ${data.recent_logs_total || 0} 条`;
      $('#msgLogPager').innerHTML = pagerHTML(state.msgData.page, data.recent_logs_total || 0, state.msgData.pageSize);
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  /* ============ Families & Drawer & Super Admin Password Reset ============ */
  async function loadFamilies() {
    try {
      const f = state.familyFilter;
      const data = await apiFetch(`/api/v1/admin/families?q=${encodeURIComponent(f.q)}&status=${encodeURIComponent(f.status)}&page=${f.page}&page_size=${f.pageSize}`);
      state.familiesData = data;
      const items = data.items || [];
      $('#familyCount').textContent = `共 ${data.total} 个家庭`;
      $('#familyTbody').innerHTML = items.length
        ? items
            .map(
              (fam, i) =>
                `<tr class="clickable" data-open-family="${esc(fam.family_code)}">` +
                `<td><div class="cell-main"><span class="avatar ${['', 'sage', 'amber', 'blue'][i % 4]}">${esc((fam.baby_nickname || fam.name || '家')[0])}</span>` +
                `<div><div class="cell-title">${esc(fam.name)}</div><div class="cell-sub mono">ID: ${esc(fam.family_code)}</div></div></div></td>` +
                `<td>${esc(fam.baby_nickname || '—')} · ${esc(fam.baby_age_label || '—')}</td>` +
                `<td class="cell-strong">${fam.members_count}</td>` +
                `<td class="cell-strong">${fam.records_count}</td>` +
                `<td>${statusBadge(fam.status)}</td>` +
                `<td class="cell-muted mono">${fmtDateTime(fam.registered_at)}</td>` +
                `<td class="cell-muted mono">${fmtDateTime(fam.last_active_at)}</td>` +
                `<td>${icon('chevron-right', 'row-arrow')}</td></tr>`,
            )
            .join('')
        : emptyRow(8, '没有符合条件的家庭');
      $('#familyFoot').textContent = `第 ${f.page} 页 · 共 ${data.total} 个家庭`;
      $('#familyPager').innerHTML = pagerHTML(f.page, data.total, f.pageSize);
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  async function openFamilyDrawer(familyCode) {
    try {
      const d = await apiFetch(`/api/v1/admin/families/${encodeURIComponent(familyCode)}`);
      state.activeDrawer = { type: 'family', code: familyCode, data: d };
      const s = d.summary;
      const b = d.baby;
      const canSupport = hasRole('platform_super', 'support');

      const membersHTML = (d.members || [])
        .map(
          (m) =>
            `<div class="member-row">` +
            `<span class="avatar sm ${esc(m.tone)}">${esc(m.username[0])}</span>` +
            `<div class="member-main"><strong>${esc(m.username)} · ${esc(m.role)}</strong>` +
            `<span>状态：${esc(m.status_label)} · 最近活跃：${fmtDateTime(m.last_active_at)}</span></div>` +
            `${m.is_active ? badgeHTML('sage', '正常') : badgeHTML('danger', '已停用')}</div>`,
        )
        .join('');

      const resetsHTML = (d.recent_resets || []).length
        ? d.recent_resets
            .map(
              (r) =>
                `<div class="mini-log-row"><span class="ml-dot"></span>` +
                `<span class="ml-main"><strong>${esc(r.reset_no)} · ${esc(RESET_REASONS[r.reason] || r.reason)}</strong>` +
                `<span>操作人：${esc(r.created_by_name)} · 过期：${fmtDateTime(r.expires_at)}</span></span>` +
                `${statusBadge(r.status)}</div>`,
            )
            .join('')
        : '<p class="cell-muted">暂无超级管理员密码重置记录</p>';

      const html =
        `<div class="drawer-head">` +
        `<div class="drawer-title"><h2>${esc(s.name)}</h2><p><span class="mono">家庭 ID: ${esc(s.family_code)}</span>${statusBadge(s.status)}</p></div>` +
        `<button class="drawer-close" type="button" data-drawer-close aria-label="关闭">${icon('close')}</button></div>` +
        `<div class="drawer-body">` +
        `<section class="drawer-section"><div class="drawer-section-head"><h3>宝宝档案</h3></div>` +
        (b
          ? `<div class="profile-box"><span class="avatar">${esc(b.nickname[0])}</span><div class="profile-main"><strong>${esc(b.nickname)}${b.full_name ? ` (${esc(b.full_name)})` : ''}</strong><span>${esc(b.age_label)} · 生日 ${esc(b.birthday)}${b.allergies ? ` · 过敏源: ${esc(b.allergies)}` : ''}</span></div></div>`
          : `<p class="cell-muted">暂无宝宝档案</p>`) +
        `</section>` +
        `<section class="drawer-section"><div class="drawer-section-head"><h3>近 7 日活跃统计</h3></div>` +
        `<div class="week-stats">` +
        `<div class="week-stat"><strong>${d.week_stats.feed_count}</strong><span>喂养</span></div>` +
        `<div class="week-stat"><strong>${d.week_stats.diaper_count}</strong><span>尿布</span></div>` +
        `<div class="week-stat"><strong>${d.week_stats.sleep_hours}h</strong><span>睡眠</span></div>` +
        `<div class="week-stat"><strong>${d.week_stats.temp_count}</strong><span>测温</span></div>` +
        `</div></section>` +
        `<section class="drawer-section"><div class="drawer-section-head"><h3>家庭成员 (${(d.members || []).length})</h3></div>${membersHTML}</section>` +
        `<section class="drawer-section"><div class="drawer-section-head"><h3>账号救援记录</h3>${canSupport ? `<button class="text-btn" type="button" id="drawerResetPwdBtn">重置超管密码</button>` : ''}</div><div class="mini-log">${resetsHTML}</div></section>` +
        `</div>` +
        (canSupport
          ? `<div class="drawer-foot">` +
            `<button class="btn btn-ghost" type="button" id="drawerExportFamily">${icon('download')}申请导出</button>` +
            `<button class="btn ${s.status === 'disabled' ? 'btn-primary' : 'btn-danger'}" type="button" id="drawerToggleFamilyStatus">${s.status === 'disabled' ? '恢复家庭' : '停用家庭'}</button>` +
            (hasRole('platform_super') ? `<button class="btn btn-danger" type="button" id="drawerPurgeFamily">紧急删除家庭</button>` : '') +
            `</div>`
          : '');

      openDrawer(html);

      if (canSupport) {
        $('#drawerResetPwdBtn')?.addEventListener('click', () => openResetSuperAdminModal(s.family_code, s.name));
        $('#drawerPurgeFamily')?.addEventListener('click', () => openPurgeFamilyModal(s.family_code, s.name));
        $('#drawerExportFamily')?.addEventListener('click', () => {
          openSensitiveModal({
            title: '申请导出家庭数据',
            subtitle: `${s.name} (${s.family_code})`,
            warnText: '提交后需由平台超级管理员审批方可执行离线打包导出。',
            submitLabel: '提交导出申请',
            onSubmit: async ({ reason, admin_password, ack }) => {
              await apiFetch(`/api/v1/admin/families/${encodeURIComponent(s.family_code)}/export`, {
                method: 'POST',
                body: { reason, admin_password, ack },
              });
              showToast('家庭导出申请已提交，等待审批');
            },
          });
        });
        $('#drawerToggleFamilyStatus')?.addEventListener('click', () => {
          const nextStatus = s.status === 'disabled' ? 'active' : 'disabled';
          openSensitiveModal({
            title: nextStatus === 'disabled' ? '确认停用家庭' : '恢复家庭访问',
            subtitle: `${s.name} (${s.family_code})`,
            warnText: nextStatus === 'disabled' ? '停用后该家庭全员会话立即失效，需恢复后才能重新登录。' : '恢复后家庭成员可正常登录使用。',
            submitLabel: nextStatus === 'disabled' ? '确认停用' : '确认恢复',
            onSubmit: async ({ reason, admin_password, ack }) => {
              await apiFetch(`/api/v1/admin/families/${encodeURIComponent(s.family_code)}/status`, {
                method: 'POST',
                body: { status: nextStatus, reason, admin_password, ack },
              });
              showToast(nextStatus === 'disabled' ? '家庭已停用' : '家庭已恢复');
              await loadFamilies();
              await openFamilyDrawer(s.family_code);
            },
          });
        });
      }
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  function openResetSuperAdminModal(familyCode, familyName) {
    openModal(
      '重置家庭超级管理员密码',
      `${familyName} · 家庭 ID ${familyCode}`,
      `<form id="resetSuperForm" class="guard-form">` +
        `<div class="guard-warn">${icon('alert')}<div>生成 16 位临时密码与 24 小时一次性重置链接（最多查看 3 次），提交后立即踢下线超管全部设备。</div></div>` +
        `<div class="field"><label class="field-label">核对 6 位家庭 ID<span class="req">*</span></label>` +
        `<input class="input mono" name="confirm_family_code" required placeholder="输入 ${esc(familyCode)}" /></div>` +
        `<div class="field"><label class="field-label">重置原因<span class="req">*</span></label>` +
        `<select class="select" name="reason"><option value="forgot_password">用户忘记密码</option><option value="phone_or_email_changed">更换手机号/邮箱</option><option value="suspected_compromise">账号疑似被盗</option><option value="other">其他</option></select></div>` +
        `<div class="field"><label class="field-label">补充说明（选填）</label><input class="input" name="reason_detail" maxlength="200" placeholder="如：微信语音核实过身份" /></div>` +
        `<div class="field"><label class="field-label">管理员登录密码复验<span class="req">*</span></label><input class="input" name="admin_password" type="password" required /></div>` +
        `<label class="check-line"><input type="checkbox" name="ack" required /><span>我已核实家长身份并确认吊销旧登录态</span></label>` +
        `<div class="inline-error" id="modalErr" hidden></div>` +
        `</form>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>` +
        `<button class="btn btn-primary" type="submit" form="resetSuperForm">生成一次性重置链接</button>`,
    );
    $('#resetSuperForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const errEl = $('#modalErr');
      errEl.hidden = true;
      const fd = new FormData(e.target);
      try {
        const res = await apiFetch(`/api/v1/admin/families/${encodeURIComponent(familyCode)}/reset-super-admin-password`, {
          method: 'POST',
          body: {
            confirm_family_code: String(fd.get('confirm_family_code') || '').trim(),
            admin_password: String(fd.get('admin_password') || ''),
            reason: String(fd.get('reason') || 'forgot_password'),
            reason_detail: String(fd.get('reason_detail') || '').trim() || null,
            ack: Boolean(fd.get('ack')),
          },
        });
        showToast('重置链接已生成并踢下线原会话');
        showResetResultModal(res, familyCode);
      } catch (err) {
        errEl.textContent = err.message;
        errEl.hidden = false;
      }
    });
  }

  function openPurgeFamilyModal(familyCode, familyName) {
    openModal(
      '紧急删除家庭',
      `${familyName} · 家庭 ID ${familyCode}`,
      `<form id="purgeFamilyForm" class="guard-form">` +
        `<div class="guard-warn">${icon('alert')}<div>此操作不可恢复：家庭资料、成员账号、宝宝档案、照护记录、成长记录、S3 文件都会被删除；审计日志保留 180 天，备份按 14 天策略自然过期。</div></div>` +
        `<div class="field"><label class="field-label">确认家庭 ID<span class="req">*</span></label><input class="input mono" name="confirm_family_code" required placeholder="输入 ${esc(familyCode)}" /></div>` +
        `<div class="field"><label class="field-label">当前管理员密码<span class="req">*</span></label><input class="input" type="password" name="admin_password" required /></div>` +
        `<div class="field"><label class="field-label">删除原因<span class="req">*</span></label><select class="select" name="reason">` +
          `<option value="user_request">用户申请注销</option><option value="test_data">测试数据清理</option>` +
          `<option value="spam">垃圾/滥用家庭</option><option value="security">安全事件</option><option value="other">其他</option>` +
        `</select></div>` +
        `<div class="field"><label class="field-label">补充说明</label><input class="input" name="reason_detail" maxlength="200" /></div>` +
        `<label class="check-line"><input type="checkbox" name="ack" required /><span>我确认已了解删除范围与不可恢复性</span></label>` +
        `<div class="inline-error" id="modalErr" hidden></div></form>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>` +
        `<button class="btn btn-danger" type="submit" form="purgeFamilyForm">确认硬删除</button>`,
    );
    $('#purgeFamilyForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      try {
        await apiFetch(`/api/v1/admin/families/${encodeURIComponent(familyCode)}/purge`, {
          method: 'POST',
          body: {
            confirm_family_code: String(fd.get('confirm_family_code') || '').trim(),
            admin_password: fd.get('admin_password'),
            reason: fd.get('reason'),
            reason_detail: String(fd.get('reason_detail') || '').trim(),
            ack: true,
          },
        });
        closeModal();
        closeDrawer();
        showToast('家庭已硬删除');
        loadFamilies();
      } catch (err) {
        $('#modalErr').textContent = err.message;
        $('#modalErr').hidden = false;
      }
    });
  }

  function showResetResultModal(res, familyCode) {
    openModal(
      '重置链接已生成（仅本次展示临时密码）',
      `单号 ${res.summary.reset_no} · 有效期至 ${fmtDateTime(res.summary.expires_at)}`,
      `<div class="reset-panel">` +
        `<div class="secret-box"><div class="sb-label">16 位一次性临时密码</div><div class="secret-value">${esc(res.temp_password)}</div><div class="sb-note">服务端仅保存哈希，关闭弹窗后无法再次查看明文。</div></div>` +
        `<div class="invite-box"><div class="invite-top"><span class="invite-token truncate">${esc(res.reset_url)}</span><button class="copy-btn" type="button" id="copyResetUrlBtn">${icon('copy')}复制链接</button></div>` +
        `<div class="invite-meta"><span>仅支持 3 次查看 · 打开链接即可直接重设新密码</span></div></div>` +
        `<div class="reset-actions">` +
        `<button class="btn btn-ghost" type="button" id="sendResetEmailBtn">${icon('mail')}发送到超管绑定邮箱</button>` +
        `<a class="btn btn-soft" target="_blank" rel="noopener" href="${esc(res.reset_url)}">${icon('external')}打开 H5 重置页</a>` +
        `</div></div>`,
      `<button class="btn btn-primary" type="button" data-modal-close>完成</button>`,
    );
    $('#copyResetUrlBtn').addEventListener('click', () => copyText(`重置链接：${res.reset_url}\n临时密码：${res.temp_password}`, '已复制重置链接与临时密码'));
    $('#sendResetEmailBtn').addEventListener('click', async () => {
      try {
        await apiFetch(`/api/v1/admin/password-resets/${encodeURIComponent(res.summary.id)}/send-email`, { method: 'POST' });
        showToast('重置通知邮件已发送（已写入脱敏发信日志）');
      } catch (err) {
        showToast(err.message, 'warn');
      }
    });
    openFamilyDrawer(familyCode);
  }

  /* ============ Registration Policy & Invites ============ */
  async function loadRegistration() {
    try {
      const pol = await apiFetch('/api/v1/admin/registration/policy');
      state.regPolicy = pol;
      $('#regOpenSwitch').checked = pol.open_registration;
      $('#regClosedTip').value = pol.closed_tip || '';
      $('#regKeepIssued').checked = pol.keep_issued_invites;
      $('#regKeepJoin').checked = pol.keep_join_entry;
      $('#regEmailVerify').checked = pol.email_verify_enabled;
      $('#regSmsVerify').checked = pol.sms_verify_enabled;
      if ($('#regRateLimitEnabled')) $('#regRateLimitEnabled').checked = pol.rate_limit_enabled !== false;
      if ($('#regRateLimitWindow')) $('#regRateLimitWindow').value = String(pol.rate_limit_window_hours || 24);
      if ($('#regRateLimitMaxIP')) $('#regRateLimitMaxIP').value = String(pol.rate_limit_max_per_ip || 3);
      if ($('#regRateLimitMaxEmail')) $('#regRateLimitMaxEmail').value = String(pol.rate_limit_max_per_email || 3);
      syncRegistrationUI();

      $('#regLogList').innerHTML = (pol.recent_logs || []).length
        ? pol.recent_logs
            .slice(0, 6)
            .map(
              (l) =>
                `<div class="mini-log-row"><span class="ml-dot"></span>` +
                `<span class="ml-main"><strong>${esc(l.action)}</strong><span>${esc(l.actor_label)} · ${esc(l.target_label)}</span></span>` +
                `<time>${fmtDateTime(l.created_at)}</time></div>`,
            )
            .join('')
        : '<p class="cell-muted">暂无准入策略变更记录</p>';
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  function syncRegistrationUI() {
    const open = $('#regOpenSwitch').checked;
    $('#regBadge').className = 'badge ' + (open ? 'badge-sage' : 'badge-amber');
    $('#regBadge').innerHTML = `<i class="dot"></i>${open ? '已开放' : '已关闭'}`;
    $('#regStateLabel').textContent = open ? '当前开放自助注册' : '当前仅限邀请注册';
    $('#regStateDesc').textContent = open ? '家长可在 App 登录页自助创建家庭并成为超级管理员。' : '家长无法自助创建家庭，需凭后台生成的注册邀请。';
    $('#regTipPreview').textContent = $('#regClosedTip').value.trim() || '当前仅限邀请注册，请联系客服获取邀请链接';

    const ev = $('#regEmailVerify').checked;
    const sv = $('#regSmsVerify').checked;
    const bothOff = !ev && !sv;
    $('#regVerifyBadge').className = 'badge ' + (bothOff ? 'badge-amber' : 'badge-sage');
    $('#regVerifyBadge').innerHTML = `<i class="dot"></i>${bothOff ? '测试模式' : '已启用验证'}`;
    $('#regVerifyNote').innerHTML = `${icon('info')}<div>${bothOff ? '当前已关闭邮箱与短信验证，测试环境无需配置发信通道即可注册。' : '已开启注册验证码校验，请确保邮箱/短信通道在「邮件与短信」页面测试可用。'}</div>`;

    const rlOn = $('#regRateLimitEnabled') ? $('#regRateLimitEnabled').checked : true;
    const winH = $('#regRateLimitWindow') ? Math.max(1, Number($('#regRateLimitWindow').value || 24)) : 24;
    const maxIP = $('#regRateLimitMaxIP') ? Math.max(1, Number($('#regRateLimitMaxIP').value || 3)) : 3;
    const maxEm = $('#regRateLimitMaxEmail') ? Math.max(1, Number($('#regRateLimitMaxEmail').value || 3)) : 3;
    if ($('#regRateLimitBadge')) {
      $('#regRateLimitBadge').className = 'badge ' + (rlOn ? 'badge-sage' : 'badge-muted');
      $('#regRateLimitBadge').innerHTML = `<i class="dot"></i>${rlOn ? '已启用' : '已关闭'}`;
    }
    if ($('#regRateLimitPreview')) {
      $('#regRateLimitPreview').textContent = rlOn
        ? `同一 IP ${winH} 小时最多 ${maxIP} 次 · 同邮箱最多 ${maxEm} 次`
        : '已关闭注册频率限制（仅建议内测期间临时放开）';
    }
    if ($('#regRateLimitFields')) {
      $('#regRateLimitFields').style.opacity = rlOn ? '1' : '0.5';
      $$('#regRateLimitFields input').forEach((inp) => { inp.disabled = !rlOn; });
    }
  }

  async function loadRegInvites() {
    try {
      const f = state.regInviteFilter;
      const data = await apiFetch(`/api/v1/admin/registration/invites?q=${encodeURIComponent(f.q)}&status=${encodeURIComponent(f.status)}&page=${f.page}&page_size=${f.pageSize}`);
      state.regInvitesData = data;
      const st = data.stats || {};
      $('#regInviteUsable').textContent = st.usable_count || 0;
      $('#regInviteRedeemed').textContent = st.redeemed_families || 0;
      $('#regInviteRemain').textContent = st.remaining_uses || 0;
      $('#regInviteExpiring').textContent = st.expiring_24h || 0;

      const items = data.items || [];
      const canWrite = hasRole('platform_super', 'ops');
      $('#regInviteCount').textContent = `共 ${data.total} 条`;
      $('#regInviteTbody').innerHTML = items.length
        ? items
            .map((it) => {
              const canAct = canWrite && it.state === 'active';
              return `<tr>` +
                `<td><div class="cell-title mono">${esc(it.code)} · ${esc(it.invite_no)}</div><div class="cell-sub">${esc(it.note)}</div></td>` +
                `<td class="cell-muted mono">${fmtDateTime(it.expires_at)}</td>` +
                `<td class="cell-strong">${it.remaining_uses} / ${it.max_uses}</td>` +
                `<td class="cell-muted">${(it.redeemed_families || []).length ? esc(it.redeemed_families.join('、')) : '尚无'}</td>` +
                `<td>${esc(it.created_by_name)}</td>` +
                `<td>${statusBadge(it.display_status)}</td>` +
                `<td><div class="cell-actions">` +
                `<button class="btn btn-ghost btn-sm" type="button" data-copy-reg="${esc(it.invite_url)}">复制</button>` +
                (canAct ? `<button class="btn btn-ghost btn-sm" type="button" data-extend-reg="${esc(it.id)}">延期</button>` : '') +
                (canAct ? `<button class="btn btn-danger btn-sm" type="button" data-revoke-reg="${esc(it.id)}">撤销</button>` : '') +
                `</div></td></tr>`;
            })
            .join('')
        : emptyRow(7, '暂无注册邀请');
      $('#regInviteFoot').textContent = `第 ${f.page} 页 · 共 ${data.total} 条`;
      $('#regInvitePager').innerHTML = pagerHTML(f.page, data.total, f.pageSize);
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  /* ============ Admins ============ */
  async function loadAdmins() {
    if (!hasRole('platform_super', 'ops')) {
      $('#adminTbody').innerHTML = emptyRow(6, '当前角色无权查看管理员账号列表');
      return;
    }
    try {
      const data = await apiFetch('/api/v1/admin/admins');
      state.adminsData = data.items || [];
      const isSuper = hasRole('platform_super');
      const curID = state.auth.admin.id;
      $('#adminTbody').innerHTML = state.adminsData
        .map((a) => {
          const isSelf = a.id === curID;
          return `<tr>` +
            `<td><div class="cell-main"><span class="avatar sm">${esc(a.name[0])}</span><div><div class="cell-title">${esc(a.name)}${isSelf ? '（我）' : ''}</div><div class="cell-sub">${esc(a.email)}</div></div></div></td>` +
            `<td>${badgeHTML(a.role === 'platform_super' ? 'coral' : a.role === 'ops' ? 'blue' : 'sage', ROLE_LABELS[a.role] || a.role)}</td>` +
            `<td>${a.twofa_enabled ? badgeHTML('sage', '已开启') : badgeHTML('muted', '未开启')}</td>` +
            `<td class="cell-muted mono">${fmtDateTime(a.last_login_at)}${a.last_login_ip ? ` · ${esc(a.last_login_ip)}` : ''}</td>` +
            `<td>${statusBadge(a.status)}</td>` +
            `<td><div class="cell-actions">` +
            (isSuper && !isSelf
              ? (a.role === 'platform_super'
                  ? `<button class="btn btn-ghost btn-sm" type="button" data-adm-kick="${esc(a.id)}">强踢</button>` +
                    `<button class="btn btn-ghost btn-sm" type="button" data-adm-reset="${esc(a.id)}">重置密码</button>`
                  : `<button class="btn btn-ghost btn-sm" type="button" data-adm-role="${esc(a.id)}" data-cur="${esc(a.role)}">改角色</button>` +
                    `<button class="btn btn-ghost btn-sm" type="button" data-adm-kick="${esc(a.id)}">强踢</button>` +
                    `<button class="btn btn-ghost btn-sm" type="button" data-adm-reset="${esc(a.id)}">重置密码</button>` +
                    `<button class="btn btn-ghost btn-sm" type="button" data-adm-transfer="${esc(a.id)}">转让超管</button>` +
                    `<button class="btn ${a.status === 'active' ? 'btn-danger' : 'btn-soft'} btn-sm" type="button" data-adm-status="${esc(a.id)}" data-next="${a.status === 'active' ? 'disabled' : 'active'}">${a.status === 'active' ? '停用' : '启用'}</button>` +
                    (a.can_delete ? `<button class="btn btn-danger btn-sm" type="button" data-adm-delete="${esc(a.id)}">删除</button>` : ''))
              : '') +
            `</div></td></tr>`;
        })
        .join('');
      $('#adminFoot').textContent = `共 ${state.adminsData.length} 位管理员`;
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  /* ============ Vaccines ============ */
  async function loadVaccines() {
    try {
      const f = state.vaccineFilter;
      const data = await apiFetch(`/api/v1/admin/vaccines?q=${encodeURIComponent(f.q)}&category=${f.category}&enabled=${f.enabled}&page=${f.page}&page_size=${f.pageSize}`);
      state.vaccinesData = data;
      const items = data.items || [];
      $('#vaxTotal').textContent = data.total || 0;
      $('#vaxEnabled').textContent = items.filter((x) => x.is_enabled).length;
      $('#vaxSelf').textContent = items.filter((x) => !x.is_free).length;
      const canEdit = hasRole('platform_super', 'ops');

      $('#vaccineCount').textContent = `共 ${data.total} 条`;
      $('#vaccineTbody').innerHTML = items.length
        ? items
            .map(
              (v) =>
                `<tr>` +
                `<td><div class="cell-title">${esc(v.name)}</div><div class="cell-sub mono">${esc(v.code)}</div></td>` +
                `<td>${v.is_free ? badgeHTML('sage', '免费 · 一类') : badgeHTML('amber', '自费 · 二类')}</td>` +
                `<td class="cell-strong">${v.total_doses} 针</td>` +
                `<td class="cell-muted">${esc(v.recommended_age_desc)}</td>` +
                `<td class="cell-muted">${esc(v.applicable_population)}</td>` +
                `<td>${v.is_enabled ? badgeHTML('sage', '启用中') : badgeHTML('muted', '已停用')}</td>` +
                `<td>${canEdit ? `<button class="btn btn-ghost btn-sm" type="button" data-edit-vax="${esc(v.id)}">编辑</button>` : ''}</td></tr>`,
            )
            .join('')
        : emptyRow(7, '暂无符合条件的疫苗条目');
      $('#vaccineFoot').textContent = `第 ${f.page} 页 · 共 ${data.total} 条`;
      $('#vaccinePager').innerHTML = pagerHTML(f.page, data.total, f.pageSize);
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  /* ============ Feedback ============ */
  async function loadFeedback() {
    try {
      const f = state.feedbackFilter;
      const data = await apiFetch(`/api/v1/admin/feedback?q=${encodeURIComponent(f.q)}&status=${f.status}&page=${f.page}&page_size=${f.pageSize}`);
      state.feedbackData = data;
      const c = data.counts || {};
      $('#fbAllNum').textContent = c.all || 0;
      $('#fbPendingNum').textContent = c.pending || 0;
      $('#fbDoingNum').textContent = c.in_progress || 0;
      $('#fbDoneNum').textContent = c.resolved || 0;
      if ($('#navFeedbackCount')) $('#navFeedbackCount').textContent = c.pending || 0;

      const items = data.items || [];
      $('#feedbackCount').textContent = `共 ${data.total} 条`;
      $('#feedbackTbody').innerHTML = items.length
        ? items
            .map(
              (t) =>
                `<tr class="clickable" data-open-feedback="${esc(t.id)}">` +
                `<td><div class="cell-title">${esc(t.contact_name || '家庭成员')}</div><div class="cell-sub mono">${esc(t.ticket_no)}</div></td>` +
                `<td><div>${esc(t.family_name)}</div><div class="cell-sub mono">${esc(t.family_code)}</div></td>` +
                `<td>${badgeHTML('muted', FB_CATEGORY_LABELS[t.category] || t.category)}</td>` +
                `<td class="truncate">${esc(t.content)}</td>` +
                `<td class="cell-muted mono">${fmtDateTime(t.created_at)}</td>` +
                `<td>${statusBadge(t.status)}</td>` +
                `<td>${icon('chevron-right', 'row-arrow')}</td></tr>`,
            )
            .join('')
        : emptyRow(7, '暂无用户反馈');
      $('#feedbackFoot').textContent = `第 ${f.page} 页 · 共 ${data.total} 条`;
      $('#feedbackPager').innerHTML = pagerHTML(f.page, data.total, f.pageSize);
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  function openFeedbackDrawer(ticketId) {
    const list = (state.feedbackData && state.feedbackData.items) || [];
    let item = list.find((x) => x.id === ticketId);
    if (!item) {
      apiFetch(`/api/v1/admin/feedback?page=1&page_size=50`).then((d) => {
        state.feedbackData = d;
        const found = (d.items || []).find((x) => x.id === ticketId);
        if (found) renderFeedbackDrawer(found);
      });
      return;
    }
    renderFeedbackDrawer(item);
  }

  function renderFeedbackDrawer(item) {
    const canHandle = hasRole('platform_super', 'support');
    const repliesHTML = (item.replies || []).length
      ? item.replies
          .map(
            (r) =>
              `<div class="thread-item is-op"><div>${esc(r.content)}</div><div class="thread-meta">${esc(r.author_label)} · ${fmtDateTime(r.created_at)}</div></div>`,
          )
          .join('')
      : '<p class="cell-muted">暂无客服回复</p>';

    openDrawer(
      `<div class="drawer-head">` +
        `<div class="drawer-title"><h2>${esc(item.ticket_no)} · ${esc(FB_CATEGORY_LABELS[item.category] || item.category)}</h2><p>${esc(item.family_name)} (${esc(item.family_code)}) ${statusBadge(item.status)}</p></div>` +
        `<button class="drawer-close" type="button" data-drawer-close aria-label="关闭">${icon('close')}</button></div>` +
        `<div class="drawer-body">` +
        `<section class="drawer-section"><div class="drawer-section-head"><h3>反馈内容</h3><span class="cell-muted">${fmtDateTime(item.created_at)}</span></div>` +
        `<div class="fb-message">${esc(item.content)}</div>` +
        (item.has_screenshots ? `<div class="note-strip" style="margin-top:10px">${icon('info')}<div>附带 ${item.screenshot_object_ids.length} 张截图对象（隐私保护策略：后台不预览用户图片内容）。</div></div>` : '') +
        `</section>` +
        (canHandle
          ? `<section class="drawer-section"><div class="drawer-section-head"><h3>工单状态</h3></div>` +
            `<div class="fb-actions">` +
            `<button class="btn btn-sm ${item.status === 'pending' ? 'btn-primary' : 'btn-ghost'}" type="button" data-fb-st="pending">待处理</button>` +
            `<button class="btn btn-sm ${item.status === 'in_progress' ? 'btn-primary' : 'btn-ghost'}" type="button" data-fb-st="in_progress">处理中</button>` +
            `<button class="btn btn-sm ${item.status === 'resolved' ? 'btn-primary' : 'btn-ghost'}" type="button" data-fb-st="resolved">已解决</button>` +
            `</div></section>` +
            `<section class="drawer-section"><div class="drawer-section-head"><h3>内部备注</h3></div>` +
            `<div class="note-box"><textarea class="textarea" id="fbInternalNote" placeholder="仅平台人员可见的内部处理备注…">${esc(item.internal_note || '')}</textarea>` +
            `<div class="note-save"><button class="btn btn-ghost btn-sm" type="button" id="fbSaveNoteBtn">保存备注</button></div></div></section>`
          : '') +
        `<section class="drawer-section"><div class="drawer-section-head"><h3>官方回复流水</h3></div><div class="thread">${repliesHTML}</div>` +
        (canHandle
          ? `<div class="fb-reply"><textarea class="textarea" id="fbReplyInput" placeholder="输入回复给家长的处理结果…"></textarea>` +
            `<button class="btn btn-primary" type="button" id="fbSendReplyBtn">发送官方回复</button></div>`
          : '') +
        `</section></div>`,
    );

    if (canHandle) {
      $$('[data-fb-st]').forEach((btn) => {
        btn.addEventListener('click', async () => {
          try {
            const updated = await apiFetch(`/api/v1/admin/feedback/${encodeURIComponent(item.id)}`, {
              method: 'PATCH',
              body: { status: btn.dataset.fbSt },
            });
            showToast('反馈状态已更新');
            await loadFeedback();
            renderFeedbackDrawer(updated);
          } catch (err) {
            showToast(err.message, 'warn');
          }
        });
      });
      $('#fbSaveNoteBtn').addEventListener('click', async () => {
        try {
          const updated = await apiFetch(`/api/v1/admin/feedback/${encodeURIComponent(item.id)}`, {
            method: 'PATCH',
            body: { internal_note: $('#fbInternalNote').value },
          });
          showToast('内部备注已保存');
          renderFeedbackDrawer(updated);
        } catch (err) {
          showToast(err.message, 'warn');
        }
      });
      $('#fbSendReplyBtn').addEventListener('click', async () => {
        const content = $('#fbReplyInput').value.trim();
        if (!content) return showToast('请输入回复内容', 'warn');
        try {
          const updated = await apiFetch(`/api/v1/admin/feedback/${encodeURIComponent(item.id)}/replies`, {
            method: 'POST',
            body: { content },
          });
          showToast('已发送官方回复');
          await loadFeedback();
          renderFeedbackDrawer(updated);
        } catch (err) {
          showToast(err.message, 'warn');
        }
      });
    }
  }

  /* ============ Member Invites ============ */
  async function loadMemberInvites() {
    try {
      const f = state.inviteFilter;
      const data = await apiFetch(`/api/v1/admin/member-invites?q=${encodeURIComponent(f.q)}&status=${f.status}&page=${f.page}&page_size=${f.pageSize}`);
      state.invitesData = data;
      const items = data.items || [];
      $('#inviteCount').textContent = `共 ${data.total} 条`;
      $('#inviteTbody').innerHTML = items.length
        ? items
            .map(
              (it) =>
                `<tr><td class="mono">${esc(it.token_preview)}</td>` +
                `<td><div>${esc(it.family_name)}</div><div class="cell-sub mono">${esc(it.family_code)}</div></td>` +
                `<td><strong>${esc(it.member_username)}</strong></td>` +
                `<td class="cell-muted mono">${fmtDateTime(it.created_at)}</td>` +
                `<td class="cell-muted mono">${fmtDateTime(it.expires_at)}</td>` +
                `<td>${statusBadge(it.status)}</td>` +
                `<td style="text-align:right"><button class="text-btn" type="button" data-open-family="${esc(it.family_code)}">查看家庭</button></td></tr>`,
            )
            .join('')
        : emptyRow(7, '暂无成员邀请记录');
      $('#inviteFoot').textContent = `第 ${f.page} 页 · 共 ${data.total} 条`;
      $('#invitePager').innerHTML = pagerHTML(f.page, data.total, f.pageSize);
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  /* ============ Audit Logs ============ */
  async function loadAuditLogs() {
    try {
      const f = state.auditFilter;
      const data = await apiFetch(`/api/v1/admin/audit-logs?q=${encodeURIComponent(f.q)}&module=${f.module}&risk_level=${f.risk}&page=${f.page}&page_size=${f.pageSize}`);
      state.auditData = data;
      const items = data.items || [];
      $('#auditCount').textContent = `共 ${data.total} 条`;
      $('#auditTbody').innerHTML = items.length
        ? items
            .map((l) => {
              const riskCls = l.risk_level === 'high' ? 'high' : l.risk_level === 'medium' ? 'mid' : 'low';
              const riskTxt = l.risk_level === 'high' ? '高风险' : l.risk_level === 'medium' ? '中风险' : '常规';
              return `<tr>` +
                `<td class="log-time">${fmtDateTime(l.created_at)}</td>` +
                `<td><strong>${esc(l.actor_label)}</strong></td>` +
                `<td>${badgeHTML('muted', MODULE_LABELS[l.module] || l.module)}</td>` +
                `<td class="truncate">${esc(l.target_label)}</td>` +
                `<td>${esc(l.action)}${l.reason ? `<div class="cell-sub">原因：${esc(l.reason)}</div>` : ''}</td>` +
                `<td><span class="audit-risk ${riskCls}">${riskTxt}</span></td>` +
                `<td class="log-ip">${esc(l.ip_address || '—')}</td></tr>`;
            })
            .join('')
        : emptyRow(7, '暂无审计记录');
      $('#auditFoot').textContent = `第 ${f.page} 页 · 共 ${data.total} 条`;
      $('#auditPager').innerHTML = pagerHTML(f.page, data.total, f.pageSize);
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  /* ============ Settings & 2FA ============ */
  function renderServerConnection(settings) {
    if ($('#settingsServerId')) $('#settingsServerId').textContent = `server_id · ${settings.server_id || '—'}`;
    if ($('#settingsServerName')) $('#settingsServerName').textContent = settings.display_name || '—';
    if ($('#settingsServerVersion')) $('#settingsServerVersion').textContent = settings.site_app_version || 'v1.5.0';
    const candidates = [];
    if (settings.lan_base_url) candidates.push(['LAN', settings.lan_base_url]);
    if (settings.wan_base_url) candidates.push(['WAN', settings.wan_base_url]);
    if ($('#serverCandidates')) {
      $('#serverCandidates').innerHTML = candidates.length
        ? candidates.map(([k, v]) => `<div class="candidate-row"><span class="cr-scope">${esc(k)}</span><span class="cr-url mono">${esc(v)}</span></div>`).join('')
        : '<div class="candidate-row"><span class="cr-scope">—</span><span class="cr-url">尚未配置候选地址，server-info 将回退到请求 Host。</span></div>';
    }
    if ($('#settingsLanInput')) $('#settingsLanInput').value = settings.lan_base_url || '';
    if ($('#settingsWanInput')) $('#settingsWanInput').value = settings.wan_base_url || '';
    if ($('#connectQrPayload')) $('#connectQrPayload').value = settings.connect_qr_payload || '';
    const note = $('#serverEnvNote');
    if (note) {
      const overrides = (settings.env_overrides || []).filter((k) => k.indexOf('network.') === 0);
      note.hidden = !overrides.length;
      note.textContent = overrides.length ? `以下地址由环境变量锁定：${overrides.join('、')}` : '';
    }
  }

  async function loadSettings() {
    try {
      const [settings, twofa, logs, tls] = await Promise.all([
        apiFetch('/api/v1/admin/settings'),
        apiFetch('/api/v1/admin/auth/2fa'),
        apiFetch('/api/v1/admin/audit-logs?page=1&page_size=50'),
        hasRole('platform_super', 'ops')
          ? apiFetch('/api/v1/admin/system/tls-certificate').catch(() => null)
          : Promise.resolve(null),
      ]);
      state.settingsData = settings;
      state.twoFAStatus = twofa;
      state.tlsCertData = tls;
      const admin = state.auth.admin;
      renderServerConnection(settings);
      renderTLSCertificate(tls);

      $('#settingsAccountCard').innerHTML =
        `<h2>当前管理员账号</h2><p class="settings-desc">账号信息与权限范围。</p>` +
        `<div class="account-row"><span class="avatar lg">${esc(admin.name[0])}</span>` +
        `<div class="account-main"><div class="account-name">${esc(admin.name)}</div><div class="account-sub">${esc(ROLE_LABELS[admin.role] || admin.role)}</div></div>` +
        `${statusBadge(admin.status)}</div>` +
        `<dl class="account-meta">` +
        `<div><dt>登录邮箱</dt><dd>${esc(admin.email)}</dd></div>` +
        `<div><dt>最近登录</dt><dd class="mono">${fmtDateTime(admin.last_login_at)}</dd></div>` +
        `<div><dt>登录 IP</dt><dd class="mono">${esc(admin.last_login_ip || '—')}</dd></div>` +
        `<div><dt>两步验证</dt><dd>${twofa.enabled ? '已开启' : '未开启'}</dd></div></dl>` +
        `<div class="config-actions" style="margin-top:12px">` +
        `<button class="btn btn-ghost btn-sm" type="button" id="changeNameBtn">修改姓名</button>` +
        `<button class="btn btn-ghost btn-sm" type="button" id="changePasswordBtn">修改密码</button></div>`;

      $('#settings2FACard').innerHTML =
        `<h2>两步验证 (2FA / TOTP)</h2><p class="settings-desc">使用 Google Authenticator / 1Password 等验证器绑定动态 6 位验证码。</p>` +
        `<div class="setting-row" style="margin-top:14px"><div class="setting-copy"><strong>当前保护状态</strong><span>${twofa.enabled ? (twofa.forced ? '已按管理员策略强制开启，无法关闭' : '登录时必须输入 6 位动态验证码') : '当前仅使用密码 + 图形验证码登录'}</span></div>` +
        `${twofa.enabled ? badgeHTML('sage', '已开启') : badgeHTML('amber', '未开启')}</div>` +
        `<div class="config-actions" style="margin-top:16px">` +
        (twofa.enabled
          ? (twofa.forced ? '' : `<button class="btn btn-danger btn-sm" type="button" id="disable2FABtn">关闭两步验证</button>`)
          : `<button class="btn btn-primary btn-sm" type="button" id="setup2FABtn">配置并开启两步验证</button>`) +
        `</div>`;

      $('#setup2FABtn')?.addEventListener('click', () => openEnable2FAModal());
      $('#disable2FABtn')?.addEventListener('click', openDisable2FAModal);

      $('#changeNameBtn')?.addEventListener('click', () => {
        openModal(
          '修改姓名',
          '姓名长度 1–20 字。',
          `<form id="changeNameForm" class="guard-form"><div class="field"><label class="field-label">新姓名</label><input class="input" name="name" maxlength="20" value="${esc(state.auth.admin.name)}" required /></div><div class="inline-error" id="modalErr" hidden></div></form>`,
          `<button class="btn btn-ghost" type="button" data-modal-close>取消</button><button class="btn btn-primary" type="submit" form="changeNameForm">保存</button>`,
        );
        $('#changeNameForm').addEventListener('submit', async (e) => {
          e.preventDefault();
          const fd = new FormData(e.target);
          try {
            const item = await apiFetch('/api/v1/admin/me', { method: 'PATCH', body: { name: fd.get('name') } });
            state.auth.admin.name = item.name;
            saveAuth(state.auth);
            closeModal();
            showToast('姓名已更新');
            loadSettings();
          } catch (err) {
            $('#modalErr').textContent = err.message;
            $('#modalErr').hidden = false;
          }
        });
      });

      $('#changePasswordBtn')?.addEventListener('click', () => {
        openModal(
          '修改密码',
          '密码 12–64 位，修改后需要重新登录。',
          `<form id="changePwdForm" class="guard-form">` +
            `<div class="field"><label class="field-label">当前密码</label><input class="input" type="password" name="current_password" required /></div>` +
            `<div class="field"><label class="field-label">新密码</label><input class="input" type="password" name="new_password" minlength="12" maxlength="64" required /></div>` +
            `<div class="field"><label class="field-label">确认新密码</label><input class="input" type="password" name="confirm_password" minlength="12" maxlength="64" required /></div>` +
            `<div class="inline-error" id="modalErr" hidden></div></form>`,
          `<button class="btn btn-ghost" type="button" data-modal-close>取消</button><button class="btn btn-primary" type="submit" form="changePwdForm">保存并重新登录</button>`,
        );
        $('#changePwdForm').addEventListener('submit', async (e) => {
          e.preventDefault();
          const fd = new FormData(e.target);
          if (fd.get('new_password') !== fd.get('confirm_password')) {
            $('#modalErr').textContent = '两次输入的新密码不一致';
            $('#modalErr').hidden = false;
            return;
          }
          try {
            await apiFetch('/api/v1/admin/auth/change-password', {
              method: 'POST',
              body: { current_password: fd.get('current_password'), new_password: fd.get('new_password') },
            });
            forceLogout('密码已修改，请重新登录');
          } catch (err) {
            $('#modalErr').textContent = err.message;
            $('#modalErr').hidden = false;
          }
        });
      });

      $('#notifyFeedback').checked = settings.notify_feedback;
      $('#notifyInvite').checked = settings.notify_invite;
      $('#notifyFamily').checked = settings.notify_family;
      if ($('#notifyBackupFailure')) $('#notifyBackupFailure').checked = settings.notify_backup_failure !== false;
      if ($('#notifyCertExpiring')) $('#notifyCertExpiring').checked = settings.notify_cert_expiring !== false;
      $('#retentionSelect').value = String(settings.disabled_family_retention_days || 180);
      $('#retentionNote').textContent = `当前策略：停用家庭的数据保留 ${settings.disabled_family_retention_days || 180} 天。`;
      if ($('#siteAdminPath')) {
        $('#siteAdminPath').value = settings.admin_path || '/admin';
        $('#siteBrandTitle').value = settings.site_brand_title || '';
        $('#siteAppVersion').value = settings.site_app_version || '';
        $('#siteContactEmail').value = settings.site_contact_email || '';
        $('#siteHeroSubtitle').value = settings.site_hero_subtitle || '';
        $('#siteIOSUrl').value = settings.site_ios_download_url || '';
        $('#siteAndroidUrl').value = settings.site_android_download_url || '';
        $('#siteReleaseNotes').value = settings.site_release_notes || '';
        $('#siteWeChatTip').value = settings.site_wechat_miniapp_tip || '';
        $('#siteICPRecord').value = settings.site_icp_record || '';
        $('#sitePoliceRecord').value = settings.site_police_record || '';
      }

      $('#settingsLogTotal').textContent = logs.total || 0;
      $('#settingsHighRiskTotal').textContent = (logs.items || []).filter((x) => x.risk_level === 'high').length;
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  async function openEnable2FAModal(opts = {}) {
    const forced = Boolean(opts && opts.forced);
    try {
      const res = await apiFetch('/api/v1/admin/auth/2fa', { method: 'POST' });
      const qrBlockHTML = res.qr_data_url
        ? `<img class="twofa-qr-img" src="${esc(res.qr_data_url)}" alt="2FA 二维码" />`
        : `<div class="inline-error">${icon('alert')}<span>二维码生成失败，请切换至 URL 连接</span></div>`;
      openModal(
        forced ? '首次登录必须启用两步验证 (2FA)' : '启用两步验证 (2FA)',
        '请使用验证器 App 扫描二维码（也可点击切换为 URL 连接或手动输入密钥），然后填写生成的 6 位验证码激活',
        `<form id="enable2FAForm" class="guard-form">` +
          (forced ? `<div class="guard-warn">${icon('alert')}<div>您的账号已被策略要求强制启用两步验证，完成绑定后方可进入管理后台。</div></div>` : '') +
          `<div class="twofa-mode-bar">` +
          `<div class="seg" role="group" aria-label="2FA 绑定方式">` +
          `<button type="button" class="is-active" data-twofa-mode="qr">二维码扫码</button>` +
          `<button type="button" data-twofa-mode="url">URL 连接 / 密钥</button>` +
          `</div>` +
          `<button type="button" class="text-btn" id="toggle2FAModeLink">切换到 URL 连接</button>` +
          `</div>` +
          `<div class="twofa-qr-panel" id="twofaQRPanel">${qrBlockHTML}<span class="cell-muted">支持 Google Authenticator / 1Password / Apple 密码</span></div>` +
          `<div class="twofa-qr-box" id="twofaURLPanel" hidden>` +
          `<div><strong>手动密钥：</strong></div>` +
          `<div class="twofa-uri-row"><code>${esc(res.secret)}</code><button type="button" class="copy-btn" id="copy2FASecretBtn">${icon('copy')}复制</button></div>` +
          `<div style="margin-top:10px"><strong>otpauth URL 连接：</strong></div>` +
          `<div class="twofa-uri-row"><code>${esc(res.otpauth_url)}</code><button type="button" class="copy-btn" id="copy2FAURLBtn">${icon('copy')}复制</button></div>` +
          `</div>` +
          `<div class="field"><label class="field-label">6 位验证码<span class="req">*</span></label><input class="input mono" name="totp_code" maxlength="6" required placeholder="输入验证器显示的 6 位数字" /></div>` +
          `<div class="inline-error" id="modalErr" hidden></div></form>`,
        (forced
          ? `<button class="btn btn-ghost" type="button" id="forced2FALogoutBtn">退出登录</button>`
          : `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>`) +
          `<button class="btn btn-primary" type="submit" form="enable2FAForm">验证并启用</button>`,
        { locked: forced },
      );

      let cur2FAMode = 'qr';
      const set2FAMode = (mode) => {
        cur2FAMode = mode === 'url' ? 'url' : 'qr';
        $('#twofaQRPanel').hidden = cur2FAMode !== 'qr';
        $('#twofaURLPanel').hidden = cur2FAMode !== 'url';
        $$('[data-twofa-mode]').forEach((b) => b.classList.toggle('is-active', b.dataset.twofaMode === cur2FAMode));
        const link = $('#toggle2FAModeLink');
        if (link) link.textContent = cur2FAMode === 'qr' ? '切换到 URL 连接' : '切换回二维码';
      };
      $$('[data-twofa-mode]').forEach((btn) => btn.addEventListener('click', () => set2FAMode(btn.dataset.twofaMode)));
      $('#toggle2FAModeLink')?.addEventListener('click', () => set2FAMode(cur2FAMode === 'qr' ? 'url' : 'qr'));
      $('#copy2FASecretBtn')?.addEventListener('click', () => copyText(res.secret, '已复制 TOTP 密钥'));
      $('#copy2FAURLBtn')?.addEventListener('click', () => copyText(res.otpauth_url, '已复制 otpauth URL 连接'));

      if (forced) {
        $('#forced2FALogoutBtn')?.addEventListener('click', async () => {
          try {
            await apiFetch('/api/v1/admin/auth/logout', { method: 'POST' });
          } catch (_) {}
          forceLogout('已退出登录');
        });
      }
      $('#enable2FAForm').addEventListener('submit', async (e) => {
        e.preventDefault();
        const code = String(new FormData(e.target).get('totp_code') || '').trim();
        try {
          await apiFetch('/api/v1/admin/auth/2fa/enable', { method: 'POST', body: { totp_code: code } });
          state.twoFALocked = false;
          state.twoFAStatus.enabled = true;
          if (state.auth && state.auth.admin) {
            state.auth.admin.twofa_enabled = true;
            saveAuth(state.auth);
          }
          await refreshTokens();
          closeModal(true);
          showToast('两步验证已开启');
          if (forced) {
            navigate(state.currentView || 'dashboard');
            refreshNavBadges();
          } else {
            loadSettings();
          }
        } catch (err) {
          $('#modalErr').textContent = err.message;
          $('#modalErr').hidden = false;
        }
      });
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  function openDisable2FAModal() {
    openModal(
      '关闭两步验证',
      '需要校验当前登录密码与当前 6 位动态验证码',
      `<form id="disable2FAForm" class="guard-form">` +
        `<div class="field"><label class="field-label">当前管理员密码<span class="req">*</span></label><input class="input" name="admin_password" type="password" required /></div>` +
        `<div class="field"><label class="field-label">6 位验证码<span class="req">*</span></label><input class="input mono" name="totp_code" maxlength="6" required /></div>` +
        `<div class="inline-error" id="modalErr" hidden></div></form>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button><button class="btn btn-danger" type="submit" form="disable2FAForm">确认关闭</button>`,
    );
    $('#disable2FAForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      try {
        await apiFetch('/api/v1/admin/auth/2fa/disable', {
          method: 'POST',
          body: { admin_password: String(fd.get('admin_password') || ''), totp_code: String(fd.get('totp_code') || '').trim() },
        });
        closeModal();
        showToast('两步验证已关闭');
        loadSettings();
      } catch (err) {
        $('#modalErr').textContent = err.message;
        $('#modalErr').hidden = false;
      }
    });
  }

  /* ============ Global Search & H5 Preview Modal ============ */
  async function openH5PreviewModal() {
    let sampleReg = null;
    try {
      const reg = await apiFetch('/api/v1/admin/registration/invites?status=active&page=1&page_size=1');
      if (reg.items && reg.items.length) sampleReg = reg.items[0];
    } catch (_) {}
    const url = sampleReg ? sampleReg.invite_url : `${window.location.origin}/join/DEMO`;
    const code = sampleReg ? sampleReg.code : '暂无可用注册邀请';
    openModal(
      'H5 落地页与移动端效果预览',
      '真实服务端 SSR 路由：/invite/{token}、/join/{code}、/reset/{token}',
      `<div class="h5-preview"><div class="h5-frame"><div class="h5-hero" style="background:linear-gradient(180deg,var(--coral-soft) 0%,var(--bg) 100%)">` +
        `<div class="h5-brand">${icon('heart')}亲亲宝贝</div>` +
        `<div class="h5-avatar">家</div><h3>H5 落地页已实时挂载</h3><p>微信内置浏览器秒开，支持口令一键复制与 App Links 唤醒</p></div>` +
        `<div class="h5-body"><div class="h5-card">` +
        `<div class="h5-row"><span>成员邀请页</span><strong>/invite/{token}</strong></div>` +
        `<div class="h5-row"><span>注册邀请页</span><strong>/join/{code}</strong></div>` +
        `<div class="h5-row"><span>超管密码重置页</span><strong>/reset/{token}</strong></div>` +
        `<div class="h5-row"><span>当前可用注册口令</span><strong class="mono">${esc(code)}</strong></div></div>` +
        (sampleReg ? `<a class="h5-primary" style="display:grid;place-items:center" target="_blank" rel="noopener" href="${esc(url)}">在新窗口打开真实 /join/${esc(code)}</a>` : '') +
        `<p class="h5-tip">您可在「家庭管理」重置超管密码或在「注册邀请」生成邀请后，直接打开对应真实落地页。</p></div></div></div>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>关闭</button>`,
      { h5: true },
    );
  }

  let searchTimer = null;
  function handleGlobalSearch(q) {
    const pop = $('#searchPop');
    const trimmed = q.trim();
    if (!trimmed) {
      pop.hidden = true;
      return;
    }
    clearTimeout(searchTimer);
    searchTimer = setTimeout(async () => {
      try {
        const [fams, fbs, vax] = await Promise.all([
          apiFetch(`/api/v1/admin/families?q=${encodeURIComponent(trimmed)}&page=1&page_size=4`),
          apiFetch(`/api/v1/admin/feedback?q=${encodeURIComponent(trimmed)}&page=1&page_size=3`),
          apiFetch(`/api/v1/admin/vaccines?q=${encodeURIComponent(trimmed)}&page=1&page_size=3`),
        ]);
        let html = '';
        if ((fams.items || []).length) {
          html += `<div class="search-group-label">家庭</div>` +
            fams.items.map((f) => `<button class="search-result" type="button" data-sr-family="${esc(f.family_code)}"><span class="avatar">${esc(f.name[0])}</span><div class="sr-main"><div class="sr-title">${esc(f.name)}</div><div class="sr-sub">ID ${esc(f.family_code)} · ${esc(f.baby_nickname || '')}</div></div>${statusBadge(f.status)}</button>`).join('');
        }
        if ((fbs.items || []).length) {
          html += `<div class="search-group-label">反馈</div>` +
            fbs.items.map((t) => `<button class="search-result" type="button" data-sr-fb="${esc(t.id)}"><span class="avatar amber">反</span><div class="sr-main"><div class="sr-title">${esc(t.ticket_no)}</div><div class="sr-sub">${esc(t.content)}</div></div>${statusBadge(t.status)}</button>`).join('');
        }
        if ((vax.items || []).length) {
          html += `<div class="search-group-label">疫苗目录</div>` +
            vax.items.map((v) => `<button class="search-result" type="button" data-sr-vax="${esc(v.name)}"><span class="avatar sage">苗</span><div class="sr-main"><div class="sr-title">${esc(v.name)}</div><div class="sr-sub">${esc(v.recommended_age_desc)}</div></div></button>`).join('');
        }
        pop.innerHTML = html || '<div class="search-empty">没有找到匹配结果</div>';
        pop.hidden = false;
      } catch (_) {}
    }, 220);
  }

  /* ============ Event Wiring ============ */
  function bindEvents() {
    $('#modal')?.addEventListener('cancel', (e) => {
      if ($('#modal')?.dataset.locked === '1') e.preventDefault();
    });
    $('#loginForm').addEventListener('submit', handleLoginSubmit);
    $('#refreshCaptcha').addEventListener('click', loadCaptcha);
    $('#togglePassword').addEventListener('click', () => {
      const inp = $('#loginPassword');
      const show = inp.type === 'password';
      inp.type = show ? 'text' : 'password';
      $('#togglePassword').innerHTML = icon(show ? 'eye-off' : 'eye');
    });
    $('#forgotBtn').addEventListener('click', () => {
      openModal('忘记管理员密码？', '平台内部员工账号安全规范', '<p class="confirm-copy">请联系另一位<strong>平台超级管理员</strong>，在「管理员账号」页面为您创建或重新初始化账号，或通过部署环境重置数据库中的引导管理员凭证。</p>', '<button class="btn btn-primary" type="button" data-modal-close>知道了</button>');
    });

    // Sidebar & navigation
    $$('.nav-item[data-view]').forEach((btn) => btn.addEventListener('click', () => navigate(btn.dataset.view)));
    $$('[data-group-toggle]').forEach((btn) => {
      btn.addEventListener('click', () => {
        const grp = btn.closest('.nav-group');
        const col = grp.classList.toggle('is-collapsed');
        btn.setAttribute('aria-expanded', String(!col));
      });
    });
    $('#menuBtn').addEventListener('click', () => $('#sidebar').classList.toggle('is-open'));
    $('#drawerScrim').addEventListener('click', closeDrawer);
    $('#h5PreviewBtn').addEventListener('click', openH5PreviewModal);
    $('#openH5FromInvites').addEventListener('click', openH5PreviewModal);
    $$('[data-h5]').forEach((el) => el.addEventListener('click', openH5PreviewModal));

    // User & notification popovers
    $('#userBtn').addEventListener('click', (e) => {
      e.stopPropagation();
      $('#notifPop').hidden = true;
      $('#userPop').hidden = !$('#userPop').hidden;
    });
    $('#notifBtn').addEventListener('click', async (e) => {
      e.stopPropagation();
      $('#userPop').hidden = true;
      const pop = $('#notifPop');
      pop.hidden = !pop.hidden;
      if (!pop.hidden) {
        try {
          const [fb, reg, sysNotifs] = await Promise.all([
            apiFetch('/api/v1/admin/feedback?status=pending&page=1&page_size=4'),
            apiFetch('/api/v1/admin/registration/invites?status=active&page=1&page_size=3'),
            hasRole('platform_super', 'ops')
              ? apiFetch('/api/v1/admin/notifications?unread_only=true').catch(() => ({ items: [] }))
              : Promise.resolve({ items: [] }),
          ]);
          const list = [];
          (sysNotifs.items || []).forEach((n) => {
            const targetView = n.kind === 'backup_failure' ? 'backup' : 'settings';
            list.push(
              `<button class="notif-item is-unread" type="button" data-read-notif="${esc(n.id)}" data-goto="${targetView}">` +
              `<span class="n-icon">${icon('alert')}</span>` +
              `<div class="n-main"><div class="n-title">${esc(n.title)}</div><div class="n-time">${esc(n.body)} · ${fmtDateTime(n.created_at)}</div></div></button>`
            );
          });
          (fb.items || []).forEach((t) => list.push(`<button class="notif-item is-unread" type="button" data-open-feedback="${esc(t.id)}"><span class="n-icon">${icon('chat')}</span><div class="n-main"><div class="n-title">${esc(t.family_name)} 提交反馈：${esc(t.ticket_no)}</div><div class="n-time">${fmtDateTime(t.created_at)}</div></div></button>`));
          if (reg.stats && reg.stats.expiring_24h > 0) {
            list.push(`<button class="notif-item" type="button" data-goto="reginvites"><span class="n-icon">${icon('ticket')}</span><div class="n-main"><div class="n-title">有 ${reg.stats.expiring_24h} 条注册邀请将在 24h 内过期</div><div class="n-time">点击前往注册邀请管理</div></div></button>`);
          }
          $('#notifList').innerHTML = list.length ? list.join('') : '<div class="search-empty">暂无待办通知</div>';
          $$('[data-read-notif]').forEach((btn) => {
            btn.addEventListener('click', () => {
              const nid = btn.dataset.readNotif;
              if (nid) apiFetch(`/api/v1/admin/notifications/${encodeURIComponent(nid)}/read`, { method: 'POST' }).catch(() => {});
            });
          });
        } catch (_) {}
      }
    });
    document.addEventListener('click', (e) => {
      if (!e.target.closest('.pop-anchor')) {
        $('#userPop').hidden = true;
        $('#notifPop').hidden = true;
      }
      if (!e.target.closest('#globalSearch')) $('#searchPop').hidden = true;
    });

    $$('[data-menu]').forEach((btn) => {
      btn.addEventListener('click', async () => {
        $('#userPop').hidden = true;
        const m = btn.dataset.menu;
        if (m === 'settings') navigate('settings');
        else if (m === 'help') openModal('系统说明', '亲亲宝贝 v1.5.0 管理后台', '<p class="confirm-copy">本后台采用 Go SSR 骨架 + RESTful JSON API（/api/v1/admin/*）架构，全部操作写入不可篡改审计日志。App 联调请确保服务端监听 8080 端口。</p>', '<button class="btn btn-primary" type="button" data-modal-close>关闭</button>');
        else if (m === 'logout') {
          try {
            await apiFetch('/api/v1/admin/auth/logout', { method: 'POST' });
          } catch (_) {}
          forceLogout('已安全退出');
        }
      });
    });

    // Global search
    $('#globalSearchInput').addEventListener('input', (e) => handleGlobalSearch(e.target.value));
    document.addEventListener('keydown', (e) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        $('#globalSearchInput')?.focus();
      }
      if (e.key === 'Escape') {
        closeDrawer();
        $('#searchPop').hidden = true;
      }
    });

    // Dashboard controls
    $('#refreshDash').addEventListener('click', loadDashboard);
    $$('#rangeSeg button').forEach((b) =>
      b.addEventListener('click', () => {
        $$('#rangeSeg button').forEach((x) => x.classList.remove('is-active'));
        b.classList.add('is-active');
        state.dashRange = Number(b.dataset.range);
        loadDashboard();
      }),
    );

    // Services & Ops
    $('#refreshServices').addEventListener('click', loadServices);
    $$('#opsStatusPills button').forEach((b) =>
      b.addEventListener('click', () => {
        $$('#opsStatusPills button').forEach((x) => x.classList.remove('is-active'));
        b.classList.add('is-active');
        state.opsFilter.status = b.dataset.opsStatus;
        state.opsFilter.page = 1;
        loadServices();
      }),
    );
    $('#opsPager').addEventListener('click', (e) => {
      const btn = e.target.closest('button[data-page]');
      if (btn && !btn.disabled) {
        state.opsFilter.page = Number(btn.dataset.page);
        loadServices();
      }
    });

    // Registration policy
    ['#regOpenSwitch', '#regClosedTip', '#regEmailVerify', '#regSmsVerify', '#regRateLimitEnabled', '#regRateLimitWindow', '#regRateLimitMaxIP', '#regRateLimitMaxEmail'].forEach((s) => $(s)?.addEventListener('input', syncRegistrationUI));
    $('#saveRegistration').addEventListener('click', async () => {
      try {
        await apiFetch('/api/v1/admin/registration/policy', {
          method: 'PATCH',
          body: {
            open_registration: $('#regOpenSwitch').checked,
            closed_tip: $('#regClosedTip').value.trim(),
            keep_issued_invites: $('#regKeepIssued').checked,
            keep_join_entry: $('#regKeepJoin').checked,
            email_verify_enabled: $('#regEmailVerify').checked,
            sms_verify_enabled: $('#regSmsVerify').checked,
            rate_limit_enabled: $('#regRateLimitEnabled').checked,
            rate_limit_window_hours: Number($('#regRateLimitWindow').value),
            rate_limit_max_per_ip: Number($('#regRateLimitMaxIP').value),
            rate_limit_max_per_email: Number($('#regRateLimitMaxEmail').value),
          },
        });
        showToast('注册与准入策略已保存');
        loadRegistration();
      } catch (err) {
        $('#modalErr').textContent = err.message;
        $('#modalErr').hidden = false;
      }
    });

    // Redis keys filter & safe delete
    $('#redisKeySearch')?.addEventListener('input', (e) => {
      state.redisKeyFilter.q = e.target.value;
      loadRedisKeys();
    });
    $$('#redisPrefixPills button').forEach((b) =>
      b.addEventListener('click', () => {
        $$('#redisPrefixPills button').forEach((x) => x.classList.remove('is-active'));
        b.classList.add('is-active');
        state.redisKeyFilter.prefix = b.dataset.prefix;
        loadRedisKeys();
      }),
    );
    $('#redisDeletePrefixBtn')?.addEventListener('click', () => {
      const pfx = state.redisKeyFilter.prefix;
      if (!pfx || pfx === 'all' || pfx === 'auth:') return;
      openSensitiveModal({
        title: `清理 Redis 前缀 ${pfx}*`,
        subtitle: '批量删除指定命名空间下的缓存/限流键',
        warnText: '将删除当前所选安全前缀下的所有键，auth:* 与 admin:setup:* 永不受影响。',
        submitLabel: '确认清理',
        onSubmit: async ({ reason, admin_password, ack }) => {
          const res = await apiFetch('/api/v1/admin/redis/keys/delete', {
            method: 'POST',
            body: { reason, admin_password, ack, prefix: pfx },
          });
          showToast(res.message || '清理完成');
          loadRedis();
        },
      });
    });

    // Reg invites
    $('#regInviteSearch').addEventListener('input', (e) => {
      state.regInviteFilter.q = e.target.value;
      state.regInviteFilter.page = 1;
      loadRegInvites();
    });
    $$('#regInvitePills button').forEach((b) =>
      b.addEventListener('click', () => {
        $$('#regInvitePills button').forEach((x) => x.classList.remove('is-active'));
        b.classList.add('is-active');
        state.regInviteFilter.status = b.dataset.status;
        state.regInviteFilter.page = 1;
        loadRegInvites();
      }),
    );
    $('#regInvitePager').addEventListener('click', (e) => {
      const btn = e.target.closest('button[data-page]');
      if (btn && !btn.disabled) {
        state.regInviteFilter.page = Number(btn.dataset.page);
        loadRegInvites();
      }
    });
    $('#createRegInvite').addEventListener('click', () => {
      openModal(
        '生成注册邀请',
        '面向新家庭的注册链接与 8 位口令，支持预设及自定义有效期与生效次数',
        `<form id="createRegInvForm" class="guard-form">` +
          `<div class="form-grid">` +
          `<div class="field"><label class="field-label">有效期</label>` +
          `<select class="select" name="expiry_preset" id="regInvExpPreset">` +
          `<option value="24">24 小时</option>` +
          `<option value="72" selected>72 小时（默认）</option>` +
          `<option value="168">7 天</option>` +
          `<option value="720">30 天</option>` +
          `<option value="custom">自定义时长…</option>` +
          `</select>` +
          `<div id="regInvExpCustomWrap" hidden style="display:flex;gap:8px;margin-top:8px">` +
          `<input class="input mono" type="number" name="expiry_custom_val" min="1" max="8760" value="48" placeholder="数量" />` +
          `<select class="select" name="expiry_custom_unit" style="width:100px;flex:none"><option value="hours">小时</option><option value="days">天</option></select>` +
          `</div></div>` +
          `<div class="field"><label class="field-label">生效次数</label>` +
          `<select class="select" name="uses_preset" id="regInvUsesPreset">` +
          `<option value="1" selected>1 次（默认）</option>` +
          `<option value="5">5 次</option>` +
          `<option value="10">10 次</option>` +
          `<option value="20">20 次</option>` +
          `<option value="custom">自定义次数…</option>` +
          `</select>` +
          `<div id="regInvUsesCustomWrap" hidden style="margin-top:8px">` +
          `<input class="input mono" type="number" name="uses_custom_val" min="1" max="10000" value="50" placeholder="1–10000 次" />` +
          `</div></div>` +
          `<div class="field span-2"><label class="field-label">用途备注<span class="req">*</span></label><input class="input" name="note" maxlength="60" required placeholder="如：小红书内测家长群" /></div>` +
          `</div><div class="inline-error" id="modalErr" hidden></div></form>`,
        `<button class="btn btn-ghost" type="button" data-modal-close>取消</button><button class="btn btn-primary" type="submit" form="createRegInvForm">生成邀请</button>`,
      );
      $('#regInvExpPreset').addEventListener('change', (e) => {
        $('#regInvExpCustomWrap').hidden = e.target.value !== 'custom';
      });
      $('#regInvUsesPreset').addEventListener('change', (e) => {
        $('#regInvUsesCustomWrap').hidden = e.target.value !== 'custom';
      });
      $('#createRegInvForm').addEventListener('submit', async (e) => {
        e.preventDefault();
        const fd = new FormData(e.target);
        let expiryHours = Number(fd.get('expiry_preset'));
        if (fd.get('expiry_preset') === 'custom') {
          const v = Number(fd.get('expiry_custom_val'));
          const u = fd.get('expiry_custom_unit');
          expiryHours = u === 'days' ? v * 24 : v;
        }
        let maxUses = Number(fd.get('uses_preset'));
        if (fd.get('uses_preset') === 'custom') {
          maxUses = Number(fd.get('uses_custom_val'));
        }
        if (!expiryHours || expiryHours < 1 || expiryHours > 8760) {
          $('#modalErr').textContent = '自定义有效期换算后需在 1–8760 小时（最长 365 天）之间';
          $('#modalErr').hidden = false;
          return;
        }
        if (!maxUses || maxUses < 1 || maxUses > 10000) {
          $('#modalErr').textContent = '生效次数需在 1–10000 次之间';
          $('#modalErr').hidden = false;
          return;
        }
        try {
          const created = await apiFetch('/api/v1/admin/registration/invites', {
            method: 'POST',
            body: {
              expiry_hours: expiryHours,
              max_uses: maxUses,
              note: String(fd.get('note') || '').trim(),
            },
          });
          showToast('注册邀请已生成');
          openModal(
            '注册邀请已生成',
            '只发给确认过的家长',
            `<div class="secret-box"><div class="sb-label">8 位注册口令</div><div class="secret-value">${esc(created.code)}</div><div class="sb-note">链接：${esc(created.invite_url)}</div></div>`,
            `<button class="btn btn-ghost" type="button" id="copyNewRegInvBtn">复制链接与口令</button><button class="btn btn-primary" type="button" data-modal-close>完成</button>`,
          );
          $('#copyNewRegInvBtn').addEventListener('click', () => copyText(`${created.invite_url} （口令：${created.code}）`));
          loadRegInvites();
        } catch (err) {
          $('#modalErr').textContent = err.message;
          $('#modalErr').hidden = false;
        }
      });
    });

    // Families
    $('#familySearch').addEventListener('input', (e) => {
      state.familyFilter.q = e.target.value;
      state.familyFilter.page = 1;
      loadFamilies();
    });
    $$('#familyPills button').forEach((b) =>
      b.addEventListener('click', () => {
        $$('#familyPills button').forEach((x) => x.classList.remove('is-active'));
        b.classList.add('is-active');
        state.familyFilter.status = b.dataset.status;
        state.familyFilter.page = 1;
        loadFamilies();
      }),
    );
    $('#familyPager').addEventListener('click', (e) => {
      const btn = e.target.closest('button[data-page]');
      if (btn && !btn.disabled) {
        state.familyFilter.page = Number(btn.dataset.page);
        loadFamilies();
      }
    });

    // Admins
    $('#addAdmin').addEventListener('click', () => {
      openModal(
        '新增平台管理员',
        '创建后返回 24h 一次性密码设置链接，不在后台回显密码',
        `<form id="addAdminForm" class="guard-form">` +
          `<div class="field"><label class="field-label">姓名<span class="req">*</span></label><input class="input" name="name" maxlength="20" required /></div>` +
          `<div class="field"><label class="field-label">登录邮箱<span class="req">*</span></label><input class="input" type="email" name="email" required /></div>` +
          `<div class="field"><label class="field-label">平台角色</label><select class="select" name="role"><option value="support">平台客服</option><option value="ops">平台运维</option></select></div>` +
          `<label class="check-line"><input type="checkbox" name="force_twofa_setup" checked /><span>建议首次登录后开启 2FA 两步验证</span></label>` +
          `<div class="inline-error" id="modalErr" hidden></div></form>`,
        `<button class="btn btn-ghost" type="button" data-modal-close>取消</button><button class="btn btn-primary" type="submit" form="addAdminForm">创建管理员</button>`,
      );
      $('#addAdminForm').addEventListener('submit', async (e) => {
        e.preventDefault();
        const fd = new FormData(e.target);
        try {
          const res = await apiFetch('/api/v1/admin/admins', {
            method: 'POST',
            body: {
              name: String(fd.get('name') || '').trim(),
              email: String(fd.get('email') || '').trim(),
              role: String(fd.get('role') || 'support'),
              force_twofa_setup: Boolean(fd.get('force_twofa_setup')),
            },
          });
          showToast('管理员账号已创建');
          openModal(
            '管理员账号已创建',
            `请将下方 24h 一次性初始化链接发送给 ${res.admin.name}`,
            `<div class="invite-box"><div class="invite-top"><span class="invite-token truncate">${esc(res.setup_url)}</span><button class="copy-btn" type="button" id="copySetupBtn">${icon('copy')}复制链接</button></div><div class="invite-meta"><span>有效期至 ${fmtDateTime(res.expires_at)}</span></div></div>`,
            `<button class="btn btn-primary" type="button" data-modal-close>完成</button>`,
          );
          $('#copySetupBtn').addEventListener('click', () => copyText(res.setup_url, '已复制管理员初始化链接'));
          loadAdmins();
        } catch (err) {
          $('#modalErr').textContent = err.message;
          $('#modalErr').hidden = false;
        }
      });
    });

    // Vaccines
    $('#vaccineSearch').addEventListener('input', (e) => {
      state.vaccineFilter.q = e.target.value;
      state.vaccineFilter.page = 1;
      loadVaccines();
    });
    $$('#vaccinePills button').forEach((b) =>
      b.addEventListener('click', () => {
        $$('#vaccinePills button').forEach((x) => x.classList.remove('is-active'));
        b.classList.add('is-active');
        state.vaccineFilter.category = b.dataset.category;
        state.vaccineFilter.page = 1;
        loadVaccines();
      }),
    );
    $('#vaccineStatus').addEventListener('change', (e) => {
      state.vaccineFilter.enabled = e.target.value;
      state.vaccineFilter.page = 1;
      loadVaccines();
    });
    $('#vaccinePager').addEventListener('click', (e) => {
      const btn = e.target.closest('button[data-page]');
      if (btn && !btn.disabled) {
        state.vaccineFilter.page = Number(btn.dataset.page);
        loadVaccines();
      }
    });
    $('#addVaccine').addEventListener('click', () => openVaccineModal(null));
    $('#importVaccines').addEventListener('click', openVaccineImportModal);

    // Feedback
    $('#feedbackSearch').addEventListener('input', (e) => {
      state.feedbackFilter.q = e.target.value;
      state.feedbackFilter.page = 1;
      loadFeedback();
    });
    $$('#feedbackPills button').forEach((b) =>
      b.addEventListener('click', () => {
        $$('#feedbackPills button').forEach((x) => x.classList.remove('is-active'));
        b.classList.add('is-active');
        state.feedbackFilter.status = b.dataset.status;
        state.feedbackFilter.page = 1;
        loadFeedback();
      }),
    );
    $('#feedbackPager').addEventListener('click', (e) => {
      const btn = e.target.closest('button[data-page]');
      if (btn && !btn.disabled) {
        state.feedbackFilter.page = Number(btn.dataset.page);
        loadFeedback();
      }
    });

    // Member Invites
    $('#inviteSearch').addEventListener('input', (e) => {
      state.inviteFilter.q = e.target.value;
      state.inviteFilter.page = 1;
      loadMemberInvites();
    });
    $$('#invitePills button').forEach((b) =>
      b.addEventListener('click', () => {
        $$('#invitePills button').forEach((x) => x.classList.remove('is-active'));
        b.classList.add('is-active');
        state.inviteFilter.status = b.dataset.status;
        state.inviteFilter.page = 1;
        loadMemberInvites();
      }),
    );
    $('#invitePager').addEventListener('click', (e) => {
      const btn = e.target.closest('button[data-page]');
      if (btn && !btn.disabled) {
        state.inviteFilter.page = Number(btn.dataset.page);
        loadMemberInvites();
      }
    });

    // Audit Logs
    $('#auditSearch').addEventListener('input', (e) => {
      state.auditFilter.q = e.target.value;
      state.auditFilter.page = 1;
      loadAuditLogs();
    });
    $$('#auditPills button').forEach((b) =>
      b.addEventListener('click', () => {
        $$('#auditPills button').forEach((x) => x.classList.remove('is-active'));
        b.classList.add('is-active');
        state.auditFilter.module = b.dataset.module;
        state.auditFilter.page = 1;
        loadAuditLogs();
      }),
    );
    $('#auditRisk').addEventListener('change', (e) => {
      state.auditFilter.risk = e.target.value;
      state.auditFilter.page = 1;
      loadAuditLogs();
    });
    $('#auditPager').addEventListener('click', (e) => {
      const btn = e.target.closest('button[data-page]');
      if (btn && !btn.disabled) {
        state.auditFilter.page = Number(btn.dataset.page);
        loadAuditLogs();
      }
    });
    $('#exportAudit').addEventListener('click', async () => {
      try {
        const f = state.auditFilter;
        const res = await apiFetch(`/api/v1/admin/audit-logs/export?q=${encodeURIComponent(f.q)}&module=${f.module}&risk_level=${f.risk}&limit=2000`, { raw: true });
        const blob = await res.blob();
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = 'dearbaby-audit-logs.csv';
        document.body.appendChild(a);
        a.click();
        a.remove();
        URL.revokeObjectURL(url);
        showToast('已导出审计日志 CSV');
      } catch (err) {
        $('#modalErr').textContent = err.message;
        $('#modalErr').hidden = false;
      }
    });

    // Settings
    $('#saveSettings').addEventListener('click', async () => {
      try {
        const curAdminBase = (document.querySelector('meta[name="admin-base"]')?.content || '/admin').trim();
        const body = {
          notify_feedback: $('#notifyFeedback').checked,
          notify_invite: $('#notifyInvite').checked,
          notify_family: $('#notifyFamily').checked,
          notify_backup_failure: $('#notifyBackupFailure') ? $('#notifyBackupFailure').checked : true,
          notify_cert_expiring: $('#notifyCertExpiring') ? $('#notifyCertExpiring').checked : true,
          disabled_family_retention_days: Number($('#retentionSelect').value),
        };
        if ($('#siteAdminPath')) {
          body.admin_path = $('#siteAdminPath').value.trim();
          body.site_brand_title = $('#siteBrandTitle').value.trim();
          body.site_app_version = $('#siteAppVersion').value.trim();
          body.site_contact_email = $('#siteContactEmail').value.trim();
          body.site_hero_subtitle = $('#siteHeroSubtitle').value.trim();
          body.site_ios_download_url = $('#siteIOSUrl').value.trim();
          body.site_android_download_url = $('#siteAndroidUrl').value.trim();
          body.site_release_notes = $('#siteReleaseNotes').value.trim();
          body.site_wechat_miniapp_tip = $('#siteWeChatTip').value.trim();
          body.site_icp_record = $('#siteICPRecord').value.trim();
          body.site_police_record = $('#sitePoliceRecord').value.trim();
        }
        const saved = await apiFetch('/api/v1/admin/settings', {
          method: 'PATCH',
          body,
        });
        if (saved && saved.admin_path && saved.admin_path !== curAdminBase) {
          showToast('管理端路径已更新，正在前往新入口…');
          setTimeout(() => { window.location.href = saved.admin_path + '/'; }, 600);
          return;
        }
        showToast('系统设置已保存');
        loadSettings();
      } catch (err) {
        showToast(err.message || '保存设置失败', 'warn');
      }
    });

    // Messaging pager & test
    $('#msgLogPager').addEventListener('click', (e) => {
      const btn = e.target.closest('button[data-page]');
      if (btn && !btn.disabled) {
        state.msgData.page = Number(btn.dataset.page);
        loadMessaging();
      }
    });
    $('#testMessaging').addEventListener('click', () => openTestMessagingModal('email'));

    // Global delegated clicks
    document.addEventListener('click', (e) => {
      const gotoBtn = e.target.closest('[data-goto]');
      if (gotoBtn) return navigate(gotoBtn.dataset.goto);

      const famBtn = e.target.closest('[data-open-family]');
      if (famBtn) return openFamilyDrawer(famBtn.dataset.openFamily);

      const fbBtn = e.target.closest('[data-open-feedback]');
      if (fbBtn) return openFeedbackDrawer(fbBtn.dataset.openFeedback);

      const srFam = e.target.closest('[data-sr-family]');
      if (srFam) {
        $('#searchPop').hidden = true;
        navigate('families');
        return openFamilyDrawer(srFam.dataset.srFamily);
      }
      const srFb = e.target.closest('[data-sr-fb]');
      if (srFb) {
        $('#searchPop').hidden = true;
        navigate('feedback');
        return openFeedbackDrawer(srFb.dataset.srFb);
      }
      const srVax = e.target.closest('[data-sr-vax]');
      if (srVax) {
        $('#searchPop').hidden = true;
        state.vaccineFilter.q = srVax.dataset.srVax;
        $('#vaccineSearch').value = srVax.dataset.srVax;
        return navigate('vaccines');
      }

      const actEl = e.target.closest('[data-action]');
      if (actEl) return handleDataAction(actEl.dataset.action, actEl);

      const copyReg = e.target.closest('[data-copy-reg]');
      if (copyReg) return copyText(copyReg.dataset.copyReg, '已复制注册邀请链接');

      const extReg = e.target.closest('[data-extend-reg]');
      if (extReg) return openExtendRegModal(extReg.dataset.extendReg);

      const revReg = e.target.closest('[data-revoke-reg]');
      if (revReg) return handleRevokeReg(revReg.dataset.revokeReg);

      const admRole = e.target.closest('[data-adm-role]');
      if (admRole) return openAdminRoleModal(admRole.dataset.admRole, admRole.dataset.cur);

      const admKick = e.target.closest('[data-adm-kick]');
      if (admKick) return handleKickAdmin(admKick.dataset.admKick);

      const admStatus = e.target.closest('[data-adm-status]');
      if (admStatus) return handleAdminStatus(admStatus.dataset.admStatus, admStatus.dataset.next);

      const admReset = e.target.closest('[data-adm-reset]');
      if (admReset) return openAdminResetModal(admReset.dataset.admReset);

      const admDelete = e.target.closest('[data-adm-delete]');
      if (admDelete) return openAdminDeleteModal(admDelete.dataset.admDelete);

      const admTransfer = e.target.closest('[data-adm-transfer]');
      if (admTransfer) return openAdminTransferModal(admTransfer.dataset.admTransfer);

      const editVax = e.target.closest('[data-edit-vax]');
      if (editVax) {
        const v = (state.vaccinesData?.items || []).find((x) => x.id === editVax.dataset.editVax);
        if (v) return openVaccineModal(v);
      }

      const bkDl = e.target.closest('[data-backup-dl]');
      if (bkDl) {
        return openSensitiveModal({
          title: '申请下载数据库备份',
          subtitle: `备份 ID ${bkDl.dataset.backupDl}`,
          warnText: '备份下载申请提交后需平台超级管理员审批。',
          submitLabel: '提交下载申请',
          onSubmit: async ({ reason, admin_password, ack }) => {
            await apiFetch(`/api/v1/admin/database/backups/${encodeURIComponent(bkDl.dataset.backupDl)}/download-requests`, {
              method: 'POST',
              body: { reason, admin_password, ack },
            });
            showToast('备份下载申请已提交');
          },
        });
      }

      const opsApp = e.target.closest('[data-ops-approve]');
      if (opsApp) {
        return openSensitiveModal({
          title: '审批通过运维申请',
          subtitle: opsApp.dataset.opsApprove,
          warnText: '审批通过后运维可执行对应变更或备份任务。',
          submitLabel: '确认批准',
          onSubmit: async ({ reason, admin_password, ack }) => {
            await apiFetch(`/api/v1/admin/ops-requests/${encodeURIComponent(opsApp.dataset.opsApprove)}/approve`, {
              method: 'POST',
              body: { reason, admin_password, ack },
            });
            showToast('申请单已批准');
            loadServices();
          },
        });
      }

      const opsRej = e.target.closest('[data-ops-reject]');
      if (opsRej) return openRejectOpsModal(opsRej.dataset.opsReject);

      const opsComp = e.target.closest('[data-ops-complete]');
      if (opsComp) return handleCompleteOps(opsComp.dataset.opsComplete);

      const redisDel = e.target.closest('[data-redis-del]');
      if (redisDel) {
        const targetKey = redisDel.dataset.redisDel;
        return openSensitiveModal({
          title: '删除指定 Redis 键',
          subtitle: targetKey,
          warnText: '删除后对应限流计数或临时会话会立即失效；受保护键不允许删除。',
          submitLabel: '确认删除',
          onSubmit: async ({ reason, admin_password, ack }) => {
            const res = await apiFetch('/api/v1/admin/redis/keys/delete', {
              method: 'POST',
              body: { reason, admin_password, ack, keys: [targetKey] },
            });
            showToast(res.message || '键已删除');
            loadRedis();
          },
        });
      }
    });
  }

  async function handleDataAction(action, el) {
    if (el && el.dataset && el.dataset.id) state.pendingBackupId = el.dataset.id;
    switch (action) {
      case 'request-restart':
        return openSensitiveModal({
          title: '提交服务重启申请',
          subtitle: '影响全部在线家庭',
          warnText: '提交后进入双人审批流，不会立即重启服务。',
          submitLabel: '提交申请',
          onSubmit: async ({ reason, admin_password, ack }) => {
            await apiFetch('/api/v1/admin/services/restart-requests', { method: 'POST', body: { reason, admin_password, ack } });
            showToast('服务重启申请已提交');
            loadServices();
          },
        });
      case 'clear-cache':
        return openSensitiveModal({
          title: '清理 Redis 安全缓存',
          subtitle: '仅清理限流与查询缓存',
          warnText: '严禁且不会删除成员/管理员会话吊销版本号键 (auth:member_ver:* / auth:admin_ver:*)。',
          submitLabel: '确认清理',
          onSubmit: async ({ reason, admin_password, ack }) => {
            const res = await apiFetch('/api/v1/admin/services/cache-clear', { method: 'POST', body: { reason, admin_password, ack } });
            showToast(res.message || '缓存已清理');
            if (state.currentView === 'redis') loadRedis();
          },
        });
      case 'goto-backend':
        return navigate('backend');
      case 'refresh-db':
        return loadDatabase();
      case 'db-check':
        try {
          const r = await apiFetch('/api/v1/admin/system/database/integrity-check', { method: 'POST', body: { mode: 'quick' } });
          const badge = $('#dbCheckBadge');
          if (badge) { badge.textContent = r.ok ? '通过' : '异常'; badge.className = 'badge ' + (r.ok ? 'badge-sage' : 'badge-danger'); }
          $('#dbCheckResult').innerHTML = `<div>${esc(r.summary)}${r.issues && r.issues.length ? ' · ' + esc(r.issues.join('; ')) : ''} · ${esc(r.latency_ms)}ms</div>`;
        } catch (err) {
          showToast(err.message, 'warn');
        }
        return;
      case 'test-db':
        try {
          const r = await apiFetch('/api/v1/admin/database/test', { method: 'POST' });
          showToast(`${r.message} (${r.latency_ms}ms)`, r.ok ? 'ok' : 'warn');
        } catch (err) {
          showToast(err.message, 'warn');
        }
        return;
      case 'backend-save':
        if (!state.backendData) return loadBackend();
        return openSensitiveModal({
          title: '保存后端配置',
          subtitle: '仅在宿主机重启后生效',
          warnText: '系统不会在线热切换后端，也不会删除旧后端数据。目标非空时必须先运行迁移工具或确认覆盖。',
          submitLabel: '保存配置',
          onSubmit: async ({ reason, admin_password, ack }) => {
            const body = Object.assign(backendRequestBody(), { reason, admin_password, ack });
            const res = await apiFetch('/api/v1/admin/system/backends', { method: 'PUT', body });
            showToast(res.message || '后端配置已保存');
            await loadBackend();
          },
        });
      case 'backend-test':
        try {
          const r = await apiFetch('/api/v1/admin/system/backends/test', { method: 'POST', body: backendRequestBody() });
          const badge = $('#backendTestBadge');
          if (badge) { badge.textContent = r.all_ok ? '全部通过' : '存在失败项'; badge.className = 'badge ' + (r.all_ok ? 'badge-sage' : 'badge-danger'); }
          $('#backendTestResult').innerHTML = ['database', 'cache', 'storage'].map((k) => {
            const item = r.results && r.results[k];
            if (!item) return '';
            return `<span class="cs-pill">${esc(k)} · ${item.ok ? '通过' : '失败'} · ${esc(item.latency_ms)}ms · ${esc(item.message || '')}</span>`;
          }).join('');
        } catch (err) {
          showToast(err.message, 'warn');
        }
        return;
      case 'save-addresses':
        try {
          const res = await apiFetch('/api/v1/admin/settings', {
            method: 'PATCH',
            body: {
              lan_base_url: ($('#settingsLanInput').value || '').trim() || null,
              wan_base_url: ($('#settingsWanInput').value || '').trim() || null,
            },
          });
          renderServerConnection(res);
          showToast('候选地址已保存');
        } catch (err) {
          showToast(err.message, 'warn');
        }
        return;
      case 'copy-connection':
        return copyText($('#connectQrPayload').value || '', '连接信息已复制');
      case 'v15-copy-tls-fp':
        return copyText((state.tlsCertData && state.tlsCertData.sha256_fingerprint) || '', 'SHA-256 指纹已复制');
      case 'v15-edit-dest':
        return openV15DestModal();
      case 'v15-open-key-modal':
        return openV15KeyModal();
      case 'v15-test-dest':
        try {
          const res = await apiFetch('/api/v1/admin/system/backup-config/test', { method: 'POST', body: {} });
          renderV15DestTestResult(res);
          showToast(res.ok ? '目的地连接与写入测试通过' : '目的地测试存在失败项', res.ok ? 'ok' : 'warn');
        } catch (err) {
          showToast(err.message, 'warn');
        }
        return;
      case 'v15-backup-now':
      case 'backup-create':
        return openSensitiveModal({
          title: '立即执行全量备份',
          subtitle: '数据库与配置全量压缩加密；local 存储同步增量媒体',
          warnText: '将使用当前备份加密密钥生成新的全量压缩加密归档。',
          submitLabel: '开始备份',
          onSubmit: async ({ reason, admin_password, ack }) => {
            await apiFetch('/api/v1/admin/system/backups', { method: 'POST', body: { reason, admin_password, ack, include_media: true } });
            showToast('备份任务已触发');
            await loadBackups();
          },
        });
      case 'v15-media-sync':
        try {
          await apiFetch('/api/v1/admin/system/backups/media-sync', { method: 'POST' });
          showToast('媒体增量同步已启动');
          await loadBackups();
        } catch (err) {
          showToast(err.message, 'warn');
        }
        return;
      case 'v15-retry-failed':
        try {
          await apiFetch('/api/v1/admin/system/backups/media-sync/retry-failed', { method: 'POST' });
          showToast('已开始重试失败媒体项');
          await loadBackups();
        } catch (err) {
          showToast(err.message, 'warn');
        }
        return;
      case 'v15-export-create':
        try {
          const output_location = $('#v15ExportLocation') ? $('#v15ExportLocation').value : 'host';
          await apiFetch('/api/v1/admin/system/backup-exports', { method: 'POST', body: { output_location } });
          showToast('完整归档导出任务已创建');
          await loadBackups();
        } catch (err) {
          showToast(err.message, 'warn');
        }
        return;
      case 'v15-export-cancel':
        try {
          const target = state.pendingBackupId;
          await apiFetch(`/api/v1/admin/system/backup-exports/${encodeURIComponent(target)}/cancel`, { method: 'POST' });
          showToast('导出任务已取消');
          await loadBackups();
        } catch (err) {
          showToast(err.message, 'warn');
        }
        return;
      case 'v15-export-download':
        return openSensitiveModal({
          title: '下载完整归档导出',
          subtitle: '一次性下载票据，写入审计日志',
          warnText: '完整归档包含家庭媒体与加密数据库快照，请妥善保存。',
          submitLabel: '验证并下载',
          onSubmit: async ({ reason, admin_password, ack }) => {
            const target = state.pendingBackupId;
            const ticket = await apiFetch(`/api/v1/admin/system/backup-exports/${encodeURIComponent(target)}/download-ticket`, {
              method: 'POST',
              body: { reason, admin_password, ack },
            });
            window.location.href = ticket.download_url;
          },
        });
      case 'v15-export-delete':
        return openSensitiveModal({
          title: '删除完整导出并释放空间',
          subtitle: '删除导出产物与任务记录',
          warnText: '删除后无法恢复，操作会写入审计日志。',
          submitLabel: '确认删除',
          onSubmit: async ({ reason, admin_password, ack }) => {
            const target = state.pendingBackupId;
            await apiFetch(`/api/v1/admin/system/backup-exports/${encodeURIComponent(target)}/delete`, {
              method: 'POST',
              body: { reason, admin_password, ack },
            });
            showToast('导出已删除并释放空间');
            await loadBackups();
          },
        });
      case 'backup-download':
        return openSensitiveModal({
          title: '下载备份',
          subtitle: '一次性票据 60 秒有效',
          warnText: '备份包含家庭数据，下载会写入审计日志。',
          submitLabel: '生成下载链接',
          onSubmit: async ({ reason, admin_password, ack }) => {
            const target = state.pendingBackupId;
            const ticket = await apiFetch(`/api/v1/admin/system/backups/${target}/download-ticket`, { method: 'POST', body: { reason, admin_password, ack } });
            window.location.href = ticket.download_url;
          },
        });
      case 'backup-delete':
        return openSensitiveModal({
          title: '删除备份',
          subtitle: '删除归档文件与任务记录',
          warnText: '删除后无法恢复，操作会写入审计日志。',
          submitLabel: '确认删除',
          onSubmit: async ({ reason, admin_password, ack }) => {
            const target = state.pendingBackupId;
            await apiFetch(`/api/v1/admin/system/backups/${target}/delete`, { method: 'POST', body: { reason, admin_password, ack } });
            showToast('备份已删除');
            await loadBackups();
          },
        });
      case 'edit-db':
        return openEditDBModal();
      case 'refresh-redis':
        return loadRedis();
      case 'test-redis':
        try {
          const r = await apiFetch('/api/v1/admin/system/cache/test', { method: 'POST' });
          showToast(`${r.message} (${r.latency_ms}ms)`, r.ok ? 'ok' : 'warn');
        } catch (err) {
          showToast(err.message, 'warn');
        }
        return;
      case 'backup-db':
        return openSensitiveModal({
          title: '申请手动全量备份',
          subtitle: 'PostgreSQL 16.2',
          warnText: '提交后需平台超级管理员审批后执行。',
          submitLabel: '提交备份申请',
          onSubmit: async ({ reason, admin_password, ack }) => {
            await apiFetch('/api/v1/admin/database/backups', { method: 'POST', body: { reason, admin_password, ack } });
            showToast('手动备份申请已提交');
          },
        });
      case 'refresh-storage':
        return loadStorage();
      case 'test-storage':
        try {
          const r = await apiFetch('/api/v1/admin/storage/test', { method: 'POST' });
          showToast(`${r.message} (${r.latency_ms}ms)`, r.ok ? 'ok' : 'warn');
        } catch (err) {
          showToast(err.message, 'warn');
        }
        return;
      case 'edit-storage':
        return openEditStorageModal();
      case 'clean-orphans':
        return openCleanOrphansModal();
      case 'edit-smtp':
        return openEditSMTPModal();
      case 'edit-sms':
        return openEditSMSModal();
      case 'test-email':
        return openTestMessagingModal('email');
      case 'test-sms':
        return openTestMessagingModal('sms');
      case 'release-upload':
        return openReleaseUploadModal();
      case 'release-policy-save':
        return saveReleasePolicy();
      case 'release-publish':
        return publishRelease(el.dataset.id);
      case 'release-delete':
        return deleteRelease(el.dataset.id);
    }
  }

  function openEditDBModal() {
    if (!hasRole('platform_super')) {
      return showToast('仅平台超级管理员可修改数据库配置', 'warn');
    }
    const c = state.dbData?.config || {};
    const ssl = c.ssl_mode || 'disable';
    openSensitiveModal({
      title: '修改受控数据库连接配置',
      subtitle: 'PostgreSQL 16.2（仅平台超管可修改）',
      warnText: '保存后将标记「待重启生效」，密码加密存储且永不回显；密码留空则保持不变。',
      extraFieldsHTML:
        `<div class="form-grid">` +
        `<div class="field"><label class="field-label">主机</label><input class="input mono" name="host" value="${esc(c.host || '')}" required /></div>` +
        `<div class="field"><label class="field-label">端口</label><input class="input mono" type="number" name="port" value="${esc(c.port || 5433)}" min="1" max="65535" required /></div>` +
        `<div class="field"><label class="field-label">数据库名</label><input class="input mono" name="db_name" value="${esc(c.db_name || '')}" required /></div>` +
        `<div class="field"><label class="field-label">账号</label><input class="input mono" name="db_user" value="${esc(c.db_user || '')}" required /></div>` +
        `<div class="field"><label class="field-label">SSL 模式</label><select class="select" name="ssl_mode">` +
        `<option value="disable" ${ssl === 'disable' ? 'selected' : ''}>disable</option>` +
        `<option value="require" ${ssl === 'require' ? 'selected' : ''}>require</option>` +
        `<option value="verify-ca" ${ssl === 'verify-ca' ? 'selected' : ''}>verify-ca</option>` +
        `<option value="verify-full" ${ssl === 'verify-full' ? 'selected' : ''}>verify-full</option></select></div>` +
        `<div class="field"><label class="field-label">新数据库密码（留空保持不变）</label><input class="input" type="password" name="new_password" autocomplete="new-password" placeholder="留空表示不修改密码" /></div>` +
        `<div class="field"><label class="field-label">最小连接数</label><input class="input mono" type="number" name="pool_min" value="${esc(c.pool_min || 4)}" min="1" max="1000" /></div>` +
        `<div class="field"><label class="field-label">最大连接数</label><input class="input mono" type="number" name="pool_max" value="${esc(c.pool_max || 30)}" min="1" max="1000" /></div>` +
        `</div>`,
      submitLabel: '保存配置',
      onSubmit: async ({ reason, admin_password, ack, formData }) => {
        const newPwd = String(formData.get('new_password') || '');
        const body = {
          reason,
          admin_password,
          ack,
          host: String(formData.get('host') || '').trim(),
          port: Number(formData.get('port')),
          db_name: String(formData.get('db_name') || '').trim(),
          db_user: String(formData.get('db_user') || '').trim(),
          ssl_mode: String(formData.get('ssl_mode') || 'disable'),
          pool_min: Number(formData.get('pool_min')),
          pool_max: Number(formData.get('pool_max')),
        };
        if (newPwd.trim()) body.new_password = newPwd;
        await apiFetch('/api/v1/admin/database', { method: 'PATCH', body });
        showToast('数据库配置已更新（待重启生效）');
        loadDatabase();
      },
    });
  }

  function openEditStorageModal() {
    if (!hasRole('platform_super')) {
      return showToast('仅平台超级管理员可修改对象存储配置', 'warn');
    }
    const c = state.storageData?.config || {};
    const vendor = c.vendor || 's3_minio';
    const pathStyle = c.use_path_style !== false;
    openSensitiveModal({
      title: '修改对象存储配置',
      subtitle: 'S3 兼容 / MinIO / 阿里云 OSS / 腾讯云 COS（仅平台超管可修改）',
      warnText: '保存后新写入即时生效并加密持久化密钥，历史文件留在原 Bucket；密钥留空则保持不变。',
      extraFieldsHTML:
        `<div class="form-grid">` +
        `<div class="field"><label class="field-label">存储类型</label><select class="select" name="vendor">` +
        `<option value="s3_minio" ${vendor === 's3_minio' ? 'selected' : ''}>s3_minio (S3 / MinIO)</option>` +
        `<option value="aliyun_oss" ${vendor === 'aliyun_oss' ? 'selected' : ''}>aliyun_oss (阿里云 OSS)</option>` +
        `<option value="tencent_cos" ${vendor === 'tencent_cos' ? 'selected' : ''}>tencent_cos (腾讯云 COS)</option></select></div>` +
        `<div class="field"><label class="field-label">Bucket</label><input class="input mono" name="bucket" value="${esc(c.bucket || '')}" required /></div>` +
        `<div class="field"><label class="field-label">内网 Endpoint</label><input class="input mono" name="endpoint" value="${esc(c.endpoint || '')}" required /></div>` +
        `<div class="field"><label class="field-label">公网签名 Endpoint</label><input class="input mono" name="public_endpoint" value="${esc(c.public_endpoint || c.endpoint || '')}" /></div>` +
        `<div class="field"><label class="field-label">Region</label><input class="input mono" name="region" value="${esc(c.region || 'us-east-1')}" /></div>` +
        `<div class="field"><label class="field-label">访问风格</label><select class="select" name="use_path_style"><option value="true" ${pathStyle ? 'selected' : ''}>Path-Style（MinIO 推荐）</option><option value="false" ${!pathStyle ? 'selected' : ''}>Virtual-Hosted（OSS/COS 推荐）</option></select></div>` +
        `<div class="field"><label class="field-label">Access Key（留空保持不变）</label><input class="input mono" name="access_key" placeholder="${esc(c.access_key_masked || '输入新的 AccessKey')}" /></div>` +
        `<div class="field"><label class="field-label">Secret Key（留空保持不变）</label><input class="input" type="password" name="new_secret_key" autocomplete="new-password" placeholder="留空表示不修改密钥" /></div>` +
        `<div class="field"><label class="field-label">单文件上限 (MB)</label><input class="input mono" type="number" name="max_file_mb" min="1" max="50" value="${esc(c.max_file_mb || 5)}" required /></div>` +
        `<div class="field"><label class="field-label">签名 TTL (分钟)</label><input class="input mono" type="number" name="signed_url_ttl_minutes" min="1" max="1440" value="${esc(c.signed_url_ttl_minutes || 15)}" /></div>` +
        `<div class="field"><label class="field-label">CDN 域名（选填）</label><input class="input mono" name="cdn_domain" value="${esc(c.cdn_domain || '')}" /></div>` +
        `<div class="field"><label class="field-label">允许类型</label><input class="input" name="allowed_types" value="${esc(c.allowed_types || 'JPG / PNG / WebP')}" /></div>` +
        `</div>`,
      submitLabel: '保存配置',
      onSubmit: async ({ reason, admin_password, ack, formData }) => {
        const cdn = String(formData.get('cdn_domain') || '').trim();
        const pubEP = String(formData.get('public_endpoint') || '').trim();
        const ak = String(formData.get('access_key') || '').trim();
        const sk = String(formData.get('new_secret_key') || '').trim();
        const body = {
          reason,
          admin_password,
          ack,
          vendor: String(formData.get('vendor') || 's3_minio'),
          bucket: String(formData.get('bucket') || '').trim(),
          endpoint: String(formData.get('endpoint') || '').trim(),
          public_endpoint: pubEP || null,
          region: String(formData.get('region') || '').trim(),
          use_path_style: formData.get('use_path_style') === 'true',
          cdn_domain: cdn || null,
          max_file_mb: Number(formData.get('max_file_mb')),
          signed_url_ttl_minutes: Number(formData.get('signed_url_ttl_minutes')),
          allowed_types: String(formData.get('allowed_types') || '').trim(),
        };
        if (ak) body.access_key = ak;
        if (sk) body.new_secret_key = sk;
        await apiFetch('/api/v1/admin/storage', { method: 'PATCH', body });
        showToast('对象存储配置已更新');
        loadStorage();
      },
    });
  }

  function openEditSMTPModal() {
    if (!hasRole('platform_super')) {
      return showToast('仅平台超级管理员可修改邮件通道配置', 'warn');
    }
    const c = state.msgData?.data?.smtp || {};
    const enc = c.encryption || 'ssl_tls';
    openSensitiveModal({
      title: '配置邮件通道 (SMTP)',
      subtitle: '用于密码重置邮件、注册验证码与通道测试',
      warnText: 'SMTP 密码将加密持久化保存且永不回显；密码留空则保留现有密码。',
      extraFieldsHTML:
        `<div class="form-grid">` +
        `<div class="field"><label class="field-label">SMTP 主机<span class="req">*</span></label><input class="input mono" name="host" value="${esc(c.host || '')}" required /></div>` +
        `<div class="field"><label class="field-label">端口<span class="req">*</span></label><input class="input mono" type="number" name="port" min="1" max="65535" value="${esc(c.port || 465)}" required /></div>` +
        `<div class="field"><label class="field-label">加密方式</label><select class="select" name="encryption">` +
        `<option value="ssl_tls" ${enc === 'ssl_tls' ? 'selected' : ''}>SSL / TLS (465)</option>` +
        `<option value="starttls" ${enc === 'starttls' ? 'selected' : ''}>STARTTLS (587)</option>` +
        `<option value="none" ${enc === 'none' ? 'selected' : ''}>无加密 (测试/内网)</option></select></div>` +
        `<div class="field"><label class="field-label">发件人名称<span class="req">*</span></label><input class="input" name="sender_name" value="${esc(c.sender_name || '亲亲宝贝')}" required /></div>` +
        `<div class="field"><label class="field-label">发件邮箱<span class="req">*</span></label><input class="input mono" type="email" name="sender_email" value="${esc(c.sender_email || '')}" required /></div>` +
        `<div class="field"><label class="field-label">退信邮箱（选填）</label><input class="input mono" type="email" name="bounce_email" value="${esc(c.bounce_email || '')}" /></div>` +
        `<div class="field"><label class="field-label">认证账号 (Username)</label><input class="input mono" name="username" value="${esc(c.username || '')}" /></div>` +
        `<div class="field"><label class="field-label">SMTP 密码 / 授权码（留空保持不变）</label><input class="input" type="password" name="new_password" autocomplete="new-password" placeholder="留空表示不修改密码" /></div>` +
        `</div>`,
      submitLabel: '保存邮件配置',
      onSubmit: async ({ reason, admin_password, ack, formData }) => {
        const bounce = String(formData.get('bounce_email') || '').trim();
        const smtp = {
          host: String(formData.get('host') || '').trim(),
          port: Number(formData.get('port')),
          encryption: String(formData.get('encryption') || 'ssl_tls'),
          sender_name: String(formData.get('sender_name') || '').trim(),
          sender_email: String(formData.get('sender_email') || '').trim(),
          bounce_email: bounce,
          username: String(formData.get('username') || '').trim(),
        };
        const newPwd = String(formData.get('new_password') || '');
        if (newPwd.trim()) smtp.new_password = newPwd;
        await apiFetch('/api/v1/admin/messaging', {
          method: 'PATCH',
          body: { reason, admin_password, ack, smtp },
        });
        showToast('邮件通道配置已保存');
        loadMessaging();
      },
    });
  }

  function openEditSMSModal() {
    if (!hasRole('platform_super')) {
      return showToast('仅平台超级管理员可修改短信通道配置', 'warn');
    }
    const c = state.msgData?.data?.sms || {};
    const prov = c.provider || 'aliyun_sms';
    openSensitiveModal({
      title: '配置短信通道 (SMS)',
      subtitle: '支持阿里云短信、腾讯云短信与自定义 HTTP 短信网关',
      warnText: 'AccessKey Secret 将加密持久化保存且永不回显；留空则保持原有密钥不变。',
      extraFieldsHTML:
        `<div class="form-grid">` +
        `<div class="field"><label class="field-label">短信服务商</label><select class="select" name="provider">` +
        `<option value="aliyun_sms" ${prov === 'aliyun_sms' ? 'selected' : ''}>aliyun_sms（阿里云短信）</option>` +
        `<option value="tencent_sms" ${prov === 'tencent_sms' ? 'selected' : ''}>tencent_sms（腾讯云短信）</option>` +
        `<option value="custom_http" ${prov === 'custom_http' ? 'selected' : ''}>custom_http（自定义 HTTP 网关）</option></select></div>` +
        `<div class="field"><label class="field-label">短信签名<span class="req">*</span></label><input class="input" name="sign_name" value="${esc(c.sign_name || '亲亲宝贝')}" required /></div>` +
        `<div class="field"><label class="field-label">模板编码 / Template ID<span class="req">*</span></label><input class="input mono" name="template_code" value="${esc(c.template_code || '')}" required /></div>` +
        `<div class="field"><label class="field-label">Region（选填）</label><input class="input mono" name="region" value="${esc(c.region || 'cn-hangzhou')}" /></div>` +
        `<div class="field"><label class="field-label">自定义网关 Endpoint（custom_http 必填）</label><input class="input mono" name="endpoint" value="${esc(c.endpoint || '')}" placeholder="https://sms.example.com/send" /></div>` +
        `<div class="field"><label class="field-label">SDK AppID（腾讯云可选）</label><input class="input mono" name="sdk_app_id" value="${esc(c.sdk_app_id || '')}" /></div>` +
        `<div class="field"><label class="field-label">AccessKey ID（留空保持不变）</label><input class="input mono" name="access_key_id" placeholder="${esc(c.access_key_masked || '输入 AccessKey ID')}" /></div>` +
        `<div class="field"><label class="field-label">AccessKey Secret（留空保持不变）</label><input class="input" type="password" name="new_access_key_secret" autocomplete="new-password" placeholder="留空表示不修改密钥" /></div>` +
        `</div>`,
      submitLabel: '保存短信配置',
      onSubmit: async ({ reason, admin_password, ack, formData }) => {
        const sms = {
          provider: String(formData.get('provider') || 'aliyun_sms'),
          sign_name: String(formData.get('sign_name') || '').trim(),
          template_code: String(formData.get('template_code') || '').trim(),
          region: String(formData.get('region') || '').trim(),
          endpoint: String(formData.get('endpoint') || '').trim(),
          sdk_app_id: String(formData.get('sdk_app_id') || '').trim(),
        };
        const ak = String(formData.get('access_key_id') || '').trim();
        const sk = String(formData.get('new_access_key_secret') || '').trim();
        if (ak) sms.access_key_id = ak;
        if (sk) sms.new_access_key_secret = sk;
        await apiFetch('/api/v1/admin/messaging', {
          method: 'PATCH',
          body: { reason, admin_password, ack, sms },
        });
        showToast('短信通道配置已保存');
        loadMessaging();
      },
    });
  }

  async function openCleanOrphansModal() {
    try {
      const data = await apiFetch('/api/v1/admin/storage/orphans');
      const items = data.items || [];
      if (!items.length) return showToast('当前没有待清理的孤儿对象');
      const previewList = items
        .slice(0, 8)
        .map((x) => `<li><code class="mono">${esc(x.object_key)}</code> (${fmtBytes(x.size_bytes)})</li>`)
        .join('');
      openSensitiveModal({
        title: '清理孤儿存储对象',
        subtitle: `共 ${data.total_count} 个对象 · 合计 ${fmtBytes(data.total_bytes)}`,
        warnText: '只删除数据库无引用的对象（头像重置或注销残留），删除后不可恢复。',
        extraFieldsHTML: `<ul class="warn-list">${previewList}${items.length > 8 ? `<li>…等共 ${items.length} 个对象</li>` : ''}</ul>`,
        submitLabel: '确认清理',
        onSubmit: async ({ reason, admin_password, ack }) => {
          const res = await apiFetch('/api/v1/admin/storage/orphans/clean', {
            method: 'POST',
            body: { reason, admin_password, ack, object_ids: items.map((x) => x.id) },
          });
          showToast(`已清理 ${res.deleted_count} 个孤儿对象，释放 ${fmtBytes(res.freed_bytes)}`);
          loadStorage();
        },
      });
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  function openTestMessagingModal(defaultChannel = 'email') {
    openModal(
      '测试消息发送',
      '写入脱敏发送日志（不存正文与敏感内容）',
      `<form id="testMsgForm" class="guard-form">` +
        `<div class="field"><label class="field-label">通道</label><select class="select" name="channel"><option value="email" ${defaultChannel === 'email' ? 'selected' : ''}>邮件 (SMTP)</option><option value="sms" ${defaultChannel === 'sms' ? 'selected' : ''}>短信 (SMS)</option></select></div>` +
        `<div class="field"><label class="field-label">接收地址<span class="req">*</span></label><input class="input" name="recipient" required placeholder="输入测试邮箱或手机号" /></div>` +
        `<div class="inline-error" id="modalErr" hidden></div></form>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button><button class="btn btn-primary" type="submit" form="testMsgForm">立即发送测试</button>`,
    );
    $('#testMsgForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      try {
        await apiFetch('/api/v1/admin/messaging/test', {
          method: 'POST',
          body: { channel: String(fd.get('channel')), recipient: String(fd.get('recipient') || '').trim() },
        });
        closeModal();
        showToast('测试消息已发送');
        loadMessaging();
      } catch (err) {
        $('#modalErr').textContent = err.message;
        $('#modalErr').hidden = false;
      }
    });
  }

  function openExtendRegModal(inviteId) {
    openModal(
      '延长注册邀请有效期',
      '仅延长过期时间，不增加可用次数；支持预设与自定义时长',
      `<form id="extRegForm" class="guard-form">` +
        `<div class="field"><label class="field-label">延长时间</label>` +
        `<select class="select" name="extend_preset" id="extRegPreset">` +
        `<option value="24">延长 24 小时</option>` +
        `<option value="72">延长 72 小时</option>` +
        `<option value="168">延长 7 天</option>` +
        `<option value="custom">自定义时长…</option>` +
        `</select>` +
        `<div id="extRegCustomWrap" hidden style="display:flex;gap:8px;margin-top:8px">` +
        `<input class="input mono" type="number" name="extend_custom_val" min="1" max="8760" value="48" />` +
        `<select class="select" name="extend_custom_unit" style="width:100px;flex:none"><option value="hours">小时</option><option value="days">天</option></select>` +
        `</div></div><div class="inline-error" id="modalErr" hidden></div></form>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button><button class="btn btn-primary" type="submit" form="extRegForm">确认延期</button>`,
    );
    $('#extRegPreset').addEventListener('change', (e) => {
      $('#extRegCustomWrap').hidden = e.target.value !== 'custom';
    });
    $('#extRegForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      let hours = Number(fd.get('extend_preset'));
      if (fd.get('extend_preset') === 'custom') {
        const v = Number(fd.get('extend_custom_val'));
        hours = fd.get('extend_custom_unit') === 'days' ? v * 24 : v;
      }
      if (!hours || hours < 1 || hours > 8760) {
        $('#modalErr').textContent = '延期小时数需在 1–8760 小时之间';
        $('#modalErr').hidden = false;
        return;
      }
      try {
        await apiFetch(`/api/v1/admin/registration/invites/${encodeURIComponent(inviteId)}/extend`, { method: 'POST', body: { extend_hours: hours } });
        closeModal();
        showToast('有效期已延长');
        loadRegInvites();
      } catch (err) {
        $('#modalErr').textContent = err.message;
        $('#modalErr').hidden = false;
      }
    });
  }

  async function handleRevokeReg(inviteId) {
    try {
      await apiFetch(`/api/v1/admin/registration/invites/${encodeURIComponent(inviteId)}/revoke`, { method: 'POST' });
      showToast('注册邀请已撤销');
      loadRegInvites();
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  function openAdminRoleModal(adminId, curRole) {
    openModal(
      '修改管理员角色',
      '修改后将刷新该管理员权限版本并踢下线重登',
      `<form id="admRoleForm" class="guard-form"><div class="field"><label class="field-label">目标角色</label><select class="select" name="role"><option value="support" ${curRole === 'support' ? 'selected' : ''}>平台客服</option><option value="ops" ${curRole === 'ops' ? 'selected' : ''}>平台运维</option></select></div><p class="field-hint">平台超级管理员唯一，请使用“转让超管”。</p></form>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button><button class="btn btn-primary" type="submit" form="admRoleForm">确认修改</button>`,
    );
    $('#admRoleForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      try {
        await apiFetch(`/api/v1/admin/admins/${encodeURIComponent(adminId)}/role`, { method: 'PATCH', body: { role: String(new FormData(e.target).get('role')) } });
        closeModal();
        showToast('管理员角色已更新');
        loadAdmins();
      } catch (err) {
        showToast(err.message, 'warn');
      }
    });
  }

  async function handleKickAdmin(adminId) {
    try {
      await apiFetch(`/api/v1/admin/admins/${encodeURIComponent(adminId)}/kick`, { method: 'POST' });
      showToast('已强制下线该管理员全设备会话');
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  async function handleAdminStatus(adminId, nextStatus) {
    try {
      await apiFetch(`/api/v1/admin/admins/${encodeURIComponent(adminId)}/status`, { method: 'POST', body: { status: nextStatus } });
      showToast(nextStatus === 'disabled' ? '管理员已停用' : '管理员已启用');
      loadAdmins();
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  function openAdminResetModal(adminId) {
    openModal(
      '重置管理员密码',
      '生成新的一次性初始化链接，旧链接立即失效，目标账号全部会话会被踢下线。',
      `<form id="admResetForm" class="guard-form">` +
        `<div class="field"><label class="field-label">当前管理员密码<span class="req">*</span></label><input class="input" type="password" name="admin_password" required /></div>` +
        `<div class="field"><label class="field-label">操作原因<span class="req">*</span></label><input class="input" name="reason" minlength="4" maxlength="300" required placeholder="例如：管理员遗失初始化链接" /></div>` +
        `<label class="check-line"><input type="checkbox" name="ack" required /><span>我确认重置该账号密码并踢下线</span></label>` +
        `<div class="inline-error" id="modalErr" hidden></div></form>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>` +
        `<button class="btn btn-primary" type="submit" form="admResetForm">生成新链接</button>`,
    );
    $('#admResetForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      try {
        const res = await apiFetch(`/api/v1/admin/admins/${encodeURIComponent(adminId)}/password-reset-link`, {
          method: 'POST',
          body: { admin_password: fd.get('admin_password'), reason: fd.get('reason'), ack: true },
        });
        openModal(
          '新初始化链接已生成',
          '仅本次显示，请立即复制并发送给管理员。',
          `<div class="invite-box"><div class="invite-top"><span class="invite-token truncate">${esc(res.setup_url)}</span><button class="copy-btn" type="button" id="copyResetSetupBtn">${icon('copy')}复制链接</button></div><div class="invite-meta"><span>有效期至 ${fmtDateTime(res.expires_at)}</span></div></div>`,
          `<button class="btn btn-primary" type="button" data-modal-close>完成</button>`,
        );
        $('#copyResetSetupBtn').addEventListener('click', () => copyText(res.setup_url, '已复制新初始化链接'));
        loadAdmins();
      } catch (err) {
        $('#modalErr').textContent = err.message;
        $('#modalErr').hidden = false;
      }
    });
  }

  function openAdminDeleteModal(adminId) {
    openModal(
      '删除管理员账号',
      '仅从未创建邀请、重置或审批记录的管理员可删除；删除后不可恢复。',
      `<p class="confirm-copy">确定删除该管理员？该账号的全部会话将立即失效，审计日志会保留。</p>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>` +
        `<button class="btn btn-danger" type="button" id="confirmAdmDelete">确认删除</button>`,
    );
    $('#confirmAdmDelete').addEventListener('click', async () => {
      try {
        await apiFetch(`/api/v1/admin/admins/${encodeURIComponent(adminId)}`, { method: 'DELETE' });
        closeModal();
        showToast('管理员已删除');
        loadAdmins();
      } catch (err) {
        showToast(err.message, 'warn');
      }
    });
  }

  function openAdminTransferModal(adminId) {
    openModal(
      '转让平台超级管理员',
      '当前超管将降为运维，目标管理员成为唯一超管；双方都需要重新登录。',
      `<form id="admTransferForm" class="guard-form">` +
        `<div class="field"><label class="field-label">当前管理员密码<span class="req">*</span></label><input class="input" type="password" name="admin_password" required /></div>` +
        `<div class="field"><label class="field-label">转让原因<span class="req">*</span></label><input class="input" name="reason" minlength="4" maxlength="300" required /></div>` +
        `<label class="check-line"><input type="checkbox" name="ack" required /><span>我确认转让超管并降级当前账号</span></label>` +
        `<div class="inline-error" id="modalErr" hidden></div></form>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>` +
        `<button class="btn btn-danger" type="submit" form="admTransferForm">确认转让</button>`,
    );
    $('#admTransferForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      try {
        await apiFetch(`/api/v1/admin/admins/${encodeURIComponent(adminId)}/transfer-super`, {
          method: 'POST',
          body: { admin_password: fd.get('admin_password'), reason: fd.get('reason'), ack: true },
        });
        closeModal();
        forceLogout('超管已转让，请使用新超管账号登录');
      } catch (err) {
        $('#modalErr').textContent = err.message;
        $('#modalErr').hidden = false;
      }
    });
  }

  function openRejectOpsModal(requestId) {
    openModal(
      '驳回运维申请单',
      requestId,
      `<form id="rejOpsForm" class="guard-form"><div class="field"><label class="field-label">驳回原因 (4–300 字)<span class="req">*</span></label><textarea class="textarea" name="reason" minlength="4" maxlength="300" required></textarea></div><div class="inline-error" id="modalErr" hidden></div></form>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button><button class="btn btn-danger" type="submit" form="rejOpsForm">确认驳回</button>`,
    );
    $('#rejOpsForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const reason = String(new FormData(e.target).get('reason') || '').trim();
      try {
        await apiFetch(`/api/v1/admin/ops-requests/${encodeURIComponent(requestId)}/reject`, { method: 'POST', body: { reason } });
        closeModal();
        showToast('已驳回申请单');
        loadServices();
      } catch (err) {
        showToast(err.message, 'warn');
      }
    });
  }

  async function handleCompleteOps(requestId) {
    try {
      await apiFetch(`/api/v1/admin/ops-requests/${encodeURIComponent(requestId)}/complete`, { method: 'POST', body: { result_note: '已在后台标记执行完成' } });
      showToast('申请单已标记完成');
      loadServices();
    } catch (err) {
      showToast(err.message, 'warn');
    }
  }

  function openVaccineModal(v) {
    const isEdit = Boolean(v);
    openModal(
      isEdit ? `编辑疫苗 · ${v.name}` : '新增标准疫苗',
      isEdit ? `编码 ${v.code} 创建后不可更改` : '新增至 0~6 岁标准疫苗目录',
      `<form id="vaxForm" class="guard-form"><div class="form-grid">` +
        (!isEdit ? `<div class="field"><label class="field-label">业务编码 (小写字母/数字/下划线)<span class="req">*</span></label><input class="input mono" name="code" pattern="[a-z0-9_]{2,40}" required placeholder="如 hib_v2" /></div>` : '') +
        `<div class="field"><label class="field-label">疫苗名称<span class="req">*</span></label><input class="input" name="name" maxlength="40" value="${esc(v?.name || '')}" required /></div>` +
        `<div class="field"><label class="field-label">类别</label><select class="select" name="is_free"><option value="true" ${!v || v.is_free ? 'selected' : ''}>免费 · 一类</option><option value="false" ${v && !v.is_free ? 'selected' : ''}>自费 · 二类</option></select></div>` +
        `<div class="field"><label class="field-label">总针次 (1–12)</label><input class="input mono" type="number" name="total_doses" min="1" max="12" value="${esc(v?.total_doses || 1)}" required /></div>` +
        `<div class="field"><label class="field-label">推荐月龄说明<span class="req">*</span></label><input class="input" name="recommended_age_desc" maxlength="40" value="${esc(v?.recommended_age_desc || '')}" required /></div>` +
        `<div class="field"><label class="field-label">各剂次月龄 (逗号分隔)</label><input class="input mono" name="dose_schedule_months" value="${esc((v?.dose_schedule_months || []).join(','))}" placeholder="例如 0,1,6" /></div>` +
        `<div class="field"><label class="field-label">适用人群</label><input class="input" name="applicable_population" maxlength="40" value="${esc(v?.applicable_population || '全部儿童')}" /></div>` +
        `<div class="field"><label class="field-label">状态</label><select class="select" name="is_enabled"><option value="true" ${!v || v.is_enabled ? 'selected' : ''}>启用</option><option value="false" ${v && !v.is_enabled ? 'selected' : ''}>停用</option></select></div>` +
        `<div class="field span-2"><label class="field-label">接种注意事项 / 专属提醒</label><textarea class="textarea" name="special_reminder">${esc(v?.special_reminder || '')}</textarea></div>` +
        `</div><div class="inline-error" id="modalErr" hidden></div></form>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button><button class="btn btn-primary" type="submit" form="vaxForm">保存</button>`,
      { wide: true },
    );
    $('#vaxForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      const months = String(fd.get('dose_schedule_months') || '')
        .split(/[,，\s]+/)
        .filter(Boolean)
        .map(Number)
        .filter((n) => !Number.isNaN(n) && n >= 0);
      const body = {
        name: String(fd.get('name') || '').trim(),
        is_free: fd.get('is_free') === 'true',
        total_doses: Number(fd.get('total_doses')),
        recommended_age_desc: String(fd.get('recommended_age_desc') || '').trim(),
        dose_schedule_months: months,
        applicable_population: String(fd.get('applicable_population') || '全部儿童').trim(),
        is_enabled: fd.get('is_enabled') === 'true',
        special_reminder: String(fd.get('special_reminder') || '').trim() || null,
      };
      try {
        if (isEdit) {
          await apiFetch(`/api/v1/admin/vaccines/${encodeURIComponent(v.id)}`, { method: 'PATCH', body });
        } else {
          body.code = String(fd.get('code') || '').trim();
          await apiFetch('/api/v1/admin/vaccines', { method: 'POST', body });
        }
        closeModal();
        showToast('疫苗条目已保存');
        loadVaccines();
      } catch (err) {
        showToast(err.message, 'warn');
      }
    });
  }

  function openVaccineImportModal() {
    openModal(
      'CSV 批量导入疫苗目录',
      '单文件 ≤ 2 MB，最多 200 行，重复编码或名称将跳过',
      `<div class="import-box">` +
        `<div class="import-hint">${icon('info')}<div><strong>CSV 列格式：</strong><p class="mono">code,name,is_free,total_doses,recommended_age_desc,dose_schedule_months</p></div></div>` +
        `<input type="file" id="vaxCsvInput" accept=".csv,text/csv" class="input" style="padding:8px" />` +
        `<div class="inline-error" id="modalErr" hidden></div></div>`,
      `<button class="btn btn-ghost" type="button" id="dlVaxTplBtn">下载 CSV 模板</button><button class="btn btn-primary" type="button" id="startVaxImpBtn">开始导入</button>`,
    );
    $('#dlVaxTplBtn').addEventListener('click', () => {
      const csv = '\uFEFFcode,name,is_free,total_doses,recommended_age_desc,dose_schedule_months\nsample_hib,示例Hib疫苗,false,4,2/3/4/18月龄,2|3|4|18\n';
      const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' });
      const u = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = u;
      a.download = 'vaccine-import-template.csv';
      a.click();
      URL.revokeObjectURL(u);
    });
    $('#startVaxImpBtn').addEventListener('click', async () => {
      const f = $('#vaxCsvInput').files[0];
      if (!f) {
        $('#modalErr').textContent = '请先选择 CSV 文件';
        $('#modalErr').hidden = false;
        return;
      }
      const fd = new FormData();
      fd.append('file', f);
      try {
        const res = await apiFetch('/api/v1/admin/vaccines/import', { method: 'POST', body: fd });
        closeModal();
        showToast(`导入完成：新增 ${res.imported_count} 条，跳过 ${res.skipped_count} 条`);
        loadVaccines();
      } catch (err) {
        showToast(err.message, 'warn');
      }
    });
  }

  /* ============ Init ============ */
  function init() {
    bindEvents();
    try {
      const remembered = localStorage.getItem(REMEMBER_EMAIL_KEY);
      if (remembered) {
        $('#loginEmail').value = remembered;
        $('#rememberMe').checked = true;
      }
    } catch (_) {}

    if (loadStoredAuth()) {
      enterConsole();
    } else {
      loadCaptcha();
    }
  }

  init();
})();
