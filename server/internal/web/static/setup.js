(function () {
  'use strict';

  var state = {
    token: sessionStorage.getItem('db_setup_token') || '',
    options: null,
    step: 1,
    database: null,
    cache: null,
    storage: null,
    adminExists: false,
    testResult: null,
    applied: false
  };

  function $(sel, root) { return (root || document).querySelector(sel); }
  function $$(sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); }
  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }
  function trim(v) { return String(v == null ? '' : v).trim(); }

  function api(path, options) {
    options = options || {};
    var headers = Object.assign({ 'Accept': 'application/json' }, options.headers || {});
    if (options.body != null) headers['Content-Type'] = 'application/json';
    if (state.token && path.indexOf('/api/v1/setup/') === 0) headers['X-Setup-Token'] = state.token;
    return fetch(path, {
      method: options.method || 'GET',
      headers: headers,
      body: options.body == null ? undefined : JSON.stringify(options.body),
      cache: 'no-store'
    }).then(function (res) {
      return res.text().then(function (text) {
        var data = null;
        try { data = text ? JSON.parse(text) : null; } catch (e) { data = null; }
        if (!res.ok) {
          var err = new Error((data && data.message) || ('请求失败（HTTP ' + res.status + '）'));
          err.code = data && data.code;
          err.details = data && data.details;
          err.status = res.status;
          throw err;
        }
        return data;
      });
    });
  }

  function showError(el, err) {
    if (!el) return;
    el.hidden = false;
    var code = err && err.code ? '[' + err.code + '] ' : '';
    el.textContent = code + (err && err.message ? err.message : String(err));
  }
  function clearError(el) { if (el) { el.hidden = true; el.textContent = ''; } }

  // --- bootstrap ---------------------------------------------------------
  function loadIdentity() {
    api('/api/v1/public/server-info').then(function (info) {
      $('#setupServerId').textContent = 'server_id · ' + info.server_id;
      if (info.setup_required === false) {
        window.location.replace('/');
        return;
      }
      document.title = '首次设置 · ' + (info.display_name || '亲亲宝贝');
    }).catch(function () {});
    api('/api/v1/setup/status').then(function (status) {
      if (status.setup_completed) window.location.replace('/');
    }).catch(function () {});
  }

  // --- token gate --------------------------------------------------------
  $('#tokenForm').addEventListener('submit', function (e) {
    e.preventDefault();
    clearError($('#tokenError'));
    var token = trim($('#setupToken').value);
    if (token.length < 16) {
      showError($('#tokenError'), { message: '令牌长度不足 16 位' });
      return;
    }
    var btn = $('#tokenBtn');
    btn.disabled = true;
    api('/api/v1/setup/verify', { method: 'POST', body: { setup_token: token } })
      .then(function (res) {
        if (!res || !res.valid) throw new Error('令牌校验未通过');
        state.token = token;
        sessionStorage.setItem('db_setup_token', token);
        return loadOptions();
      })
      .catch(function (err) { showError($('#tokenError'), err); })
      .then(function () { btn.disabled = false; });
  });

  function loadOptions() {
    return api('/api/v1/setup/options').then(function (opts) {
      state.options = opts;
      state.adminExists = !!opts.admin_exists;
      state.database = normalizeDatabase(opts.effective.database);
      state.cache = normalizeCache(opts.effective.cache);
      state.storage = normalizeStorage(opts.effective.storage);
      state.database.backend = pickAvailable(opts.database, state.database.backend);
      state.cache.backend = pickAvailable(opts.cache, state.cache.backend);
      state.storage.backend = pickAvailable(opts.storage, state.storage.backend);
      $('#tokenGate').hidden = true;
      $('#wizard').hidden = false;
      renderChoices();
      renderForms();
      renderEnvNotes();
      setStep(1);
    }).catch(function (err) {
      if (err && err.status === 410) {
        window.location.replace('/');
        return;
      }
      showError($('#tokenError'), err);
      $('#tokenGate').hidden = false;
    });
  }

  function pickAvailable(list, current) {
    if (!list || !list.length) return current;
    for (var i = 0; i < list.length; i += 1) { if (list[i].id === current) return current; }
    return list[0].id;
  }

  function normalizeDatabase(d) {
    d = d || { backend: 'sqlite' };
    var pg = d.postgres || {};
    return {
      backend: d.backend || 'sqlite',
      sqlite: Object.assign({ path: '', busy_timeout_ms: 5000, synchronous: 'FULL' }, d.sqlite || {}),
      postgres: {
        host: pg.host || '', port: pg.port || 5432, db_name: pg.db_name || '',
        db_user: pg.db_user || '', password: '', ssl_mode: pg.ssl_mode || 'disable',
        pool_min: pg.pool_min || 4, pool_max: pg.pool_max || 30,
        password_configured: !!pg.password_configured
      }
    };
  }
  function normalizeCache(c) {
    c = c || { backend: 'none' };
    var r = c.redis || {};
    return {
      backend: c.backend || 'none',
      redis: { addr: r.addr || '', password: '', db: r.db || 0, password_configured: !!r.password_configured }
    };
  }
  function normalizeStorage(s) {
    s = s || { backend: 'local' };
    var s3 = s.s3 || {};
    return {
      backend: s.backend || 'local',
      local: { root_dir: (s.local && s.local.root_dir) || '' },
      s3: {
        endpoint: s3.endpoint || '', bucket: s3.bucket_masked ? '' : (s3.bucket || ''),
        region: s3.region || 'us-east-1', access_key: '', secret_key: '',
        use_path_style: s3.use_path_style !== false,
        access_key_masked: s3.access_key_masked || '', secret_configured: Boolean(s3.secret_configured),
        bucket_masked: s3.bucket_masked || ''
      }
    };
  }

  function overrides() { return (state.options && state.options.env_overrides) || []; }
  function locked(field) { return overrides().indexOf(field) !== -1; }
  function lockAttr(field) { return locked(field) ? ' disabled data-env-locked="1"' : ''; }

  function renderEnvNotes() {
    var groups = [
      ['#dbEnvNote', ['database.backend', 'database.sqlite.path', 'database.postgres.host', 'database.postgres.port', 'database.postgres.db_name', 'database.postgres.db_user', 'database.postgres.password', 'database.postgres.dsn']],
      ['#cacheEnvNote', ['cache.backend', 'cache.redis.addr', 'cache.redis.password', 'cache.redis.db']],
      ['#storageEnvNote', ['storage.backend', 'storage.s3.endpoint', 'storage.s3.bucket', 'storage.s3.region', 'storage.s3.access_key', 'storage.s3.secret_key']]
    ];
    groups.forEach(function (g) {
      var el = $(g[0]);
      var hits = overrides().filter(function (k) { return g[1].indexOf(k) !== -1; });
      if (hits.length) {
        el.hidden = false;
        el.textContent = '以下字段由环境变量覆盖，页面修改不会生效：' + hits.join('、');
      } else {
        el.hidden = true;
      }
    });
  }

  function renderChoices() {
    var opts = state.options;
    function render(container, list, current, onPick) {
      container.innerHTML = list.map(function (o) {
        return '<button type="button" class="choice ' + (o.id === current ? 'is-selected' : '') + '" data-id="' + esc(o.id) + '" role="radio" aria-checked="' + (o.id === current) + '">' +
          '<strong>' + esc(o.name) + (o.is_default ? '<span class="tag">默认</span>' : '') + '</strong>' +
          '<span>' + esc(o.description) + '</span></button>';
      }).join('');
      $$('.choice', container).forEach(function (btn) {
        btn.addEventListener('click', function () { onPick(btn.dataset.id); });
      });
    }
    render($('#dbChoices'), opts.database, state.database.backend, function (id) {
      state.database.backend = id; renderChoices(); renderForms();
    });
    render($('#cacheChoices'), opts.cache, state.cache.backend, function (id) {
      state.cache.backend = id; renderChoices(); renderForms();
    });
    render($('#storageChoices'), opts.storage, state.storage.backend, function (id) {
      state.storage.backend = id; renderChoices(); renderForms();
    });
  }

  function renderForms() {
    var db = state.database, pg = db.postgres;
    $('#dbForm').innerHTML = db.backend === 'postgres' ? [
      field('数据库主机', 'dbHost', 'text', pg.host, '', 'database.postgres.host', '127.0.0.1'),
      field('端口', 'dbPort', 'number', pg.port, '', 'database.postgres.port', '5432'),
      field('数据库名', 'dbName', 'text', pg.db_name, '', 'database.postgres.db_name', 'dear_baby'),
      field('用户名', 'dbUser', 'text', pg.db_user, '', 'database.postgres.db_user', 'dearbaby'),
      field('密码', 'dbPassword', 'password', '', pg.password_configured ? '留空表示保留现有密码' : '数据库密码', 'database.postgres.password', ''),
      selectField('SSL 模式', 'dbSSL', pg.ssl_mode, [['disable', 'disable'], ['require', 'require'], ['verify-ca', 'verify-ca'], ['verify-full', 'verify-full']], 'database.postgres.ssl_mode'),
      field('连接池下限', 'dbPoolMin', 'number', pg.pool_min, '', 'database.postgres.pool_min', '4'),
      field('连接池上限', 'dbPoolMax', 'number', pg.pool_max, '', 'database.postgres.pool_max', '30')
    ].join('') : [
      field('SQLite 文件路径', 'sqlitePath', 'text', db.sqlite.path, '', 'database.sqlite.path', '/data/dearbaby.db', true)
    ].join('');

    var redis = state.cache.redis;
    $('#cacheForm').innerHTML = state.cache.backend === 'redis' ? [
      field('Redis 地址', 'redisAddr', 'text', redis.addr, '', 'cache.redis.addr', '127.0.0.1:6379', true),
      field('密码', 'redisPassword', 'password', '', redis.password_configured ? '留空表示保留现有密码' : '无密码可留空', 'cache.redis.password', ''),
      field('DB 序号', 'redisDB', 'number', redis.db, '', 'cache.redis.db', '0')
    ].join('') : '';

    var s3 = state.storage.s3;
    $('#storageForm').innerHTML = state.storage.backend === 's3' ? [
      field('Endpoint', 's3Endpoint', 'text', s3.endpoint, '', 'storage.s3.endpoint', 'https://s3.example.com', true),
      field('Bucket', 's3Bucket', 'text', '', s3.bucket_masked ? '留空表示保留现有 Bucket（' + s3.bucket_masked + '）' : 'Bucket 名称', 'storage.s3.bucket', '', true),
      field('Region', 's3Region', 'text', s3.region, '', 'storage.s3.region', 'us-east-1'),
      field('Access Key', 's3AccessKey', 'text', '', s3.access_key_masked ? '留空表示保留现有 Key（' + s3.access_key_masked + '）' : 'Access Key', 'storage.s3.access_key', ''),
      field('Secret Key', 's3SecretKey', 'password', '', s3.secret_configured ? '留空表示保留现有 Secret' : 'Secret Key', 'storage.s3.secret_key', ''),
      selectField('Path-Style', 's3PathStyle', s3.use_path_style ? 'true' : 'false', [['true', '是（MinIO 默认）'], ['false', '否']], 'storage.s3.use_path_style')
    ].join('') : '';

    $('#adminHeading').textContent = state.adminExists ? '沿用目标库现有管理员' : '创建首个平台超级管理员';
    $('#adminExistsNote').hidden = !state.adminExists;
    $('#adminForm').hidden = state.adminExists;
    bindFormInputs();
  }

  function field(label, id, type, value, placeholder, envKey, ph2, wide) {
    var req = envKey && !locked(envKey) ? '<span class="req">*</span>' : '';
    return '<label class="field' + (wide ? ' is-wide' : '') + '"><span class="field-label">' + esc(label) + ' ' + req + '</span>' +
      '<input class="input" id="' + id + '" type="' + type + '" value="' + esc(value == null ? '' : value) + '" placeholder="' + esc(placeholder || ph2 || '') + '"' + lockAttr(envKey) + ' /></label>';
  }
  function selectField(label, id, value, options, envKey) {
    var body = options.map(function (o) {
      return '<option value="' + esc(o[0]) + '"' + (String(o[0]) === String(value) ? ' selected' : '') + '>' + esc(o[1]) + '</option>';
    }).join('');
    return '<label class="field"><span class="field-label">' + esc(label) + '</span><select class="select" id="' + id + '"' + lockAttr(envKey) + '>' + body + '</select></label>';
  }

  function bindFormInputs() {
    var map = {
      dbHost: ['postgres', 'host'], dbPort: ['postgres', 'port'], dbName: ['postgres', 'db_name'],
      dbUser: ['postgres', 'db_user'], dbPassword: ['postgres', 'password'], dbSSL: ['postgres', 'ssl_mode'],
      dbPoolMin: ['postgres', 'pool_min'], dbPoolMax: ['postgres', 'pool_max'],
      sqlitePath: ['sqlite', 'path']
    };
    Object.keys(map).forEach(function (id) {
      var el = document.getElementById(id); if (!el) return;
      el.addEventListener('input', function () {
        var target = state.database[map[id][0]];
        target[map[id][1]] = id === 'dbPort' || id === 'dbPoolMin' || id === 'dbPoolMax' ? Number(el.value || 0) : el.value;
      });
    });
    var cMap = { redisAddr: ['redis', 'addr'], redisPassword: ['redis', 'password'], redisDB: ['redis', 'db'] };
    Object.keys(cMap).forEach(function (id) {
      var el = document.getElementById(id); if (!el) return;
      el.addEventListener('input', function () {
        state.cache[cMap[id][0]][cMap[id][1]] = id === 'redisDB' ? Number(el.value || 0) : el.value;
      });
    });
    var sMap = {
      s3Endpoint: ['s3', 'endpoint'], s3Bucket: ['s3', 'bucket'], s3Region: ['s3', 'region'],
      s3AccessKey: ['s3', 'access_key'], s3SecretKey: ['s3', 'secret_key'], s3PathStyle: ['s3', 'use_path_style']
    };
    Object.keys(sMap).forEach(function (id) {
      var el = document.getElementById(id); if (!el) return;
      el.addEventListener('input', function () {
        var key = sMap[id][1];
        if (key === 'use_path_style') state.storage.s3[key] = el.value === 'true';
        else state.storage.s3[key] = el.value;
      });
      if (el.tagName === 'SELECT') {
        el.addEventListener('change', function () {
          if (sMap[id][1] === 'use_path_style') state.storage.s3.use_path_style = el.value === 'true';
        });
      }
    });
  }

  // --- navigation --------------------------------------------------------
  function setStep(step) {
    state.step = Math.min(6, Math.max(1, step));
    $$('.wizard-step').forEach(function (el) { el.hidden = Number(el.dataset.panel) !== state.step; });
    $$('#stepper li').forEach(function (li) {
      var n = Number(li.dataset.step);
      li.classList.toggle('is-active', n === state.step);
      li.classList.toggle('is-done', n < state.step);
    });
    $('#stepLabel').textContent = '第 ' + state.step + ' 步 / 共 6 步';
    $('#prevBtn').disabled = state.step === 1 || state.applied;
    $('#nextBtn').hidden = state.step === 6;
    if (state.step === 5) renderSummary();
    if (state.step === 6) $('#applyBtn').disabled = state.applied;
    window.scrollTo({ top: 0, behavior: 'smooth' });
  }

  $('#prevBtn').addEventListener('click', function () { setStep(state.step - 1); });
  $('#nextBtn').addEventListener('click', function () {
    var err = validateStep(state.step);
    if (err) { alert(err); return; }
    setStep(state.step + 1);
  });

  function validateStep(step) {
    if (step === 1) {
      if (state.database.backend === 'postgres') {
        var pg = state.database.postgres;
        if (!trim(pg.host) || !trim(pg.db_name) || !trim(pg.db_user)) return '请填写 PostgreSQL 主机、数据库名和用户名';
        if (!pg.password && !pg.password_configured) return '请填写 PostgreSQL 密码';
      }
    }
    if (step === 2 && state.cache.backend === 'redis' && !trim(state.cache.redis.addr)) return '请填写 Redis 地址';
    if (step === 3 && state.storage.backend === 's3') {
      var s3 = state.storage.s3;
      if (!trim(s3.endpoint)) return '请填写 S3 Endpoint';
      if (!trim(s3.bucket) && !s3.bucket_masked) return '请填写 S3 Bucket';
      if (!trim(s3.access_key) && !s3.access_key_masked) return '请填写 S3 Access Key';
      if (!trim(s3.secret_key) && !s3.secret_configured) return '请填写 S3 Secret Key';
    }
    if (step === 4 && !state.adminExists) {
      if (!trim($('#adminEmail').value) || !trim($('#adminName').value)) return '请填写管理员邮箱与显示名称';
      var p1 = $('#adminPassword').value, p2 = $('#adminPassword2').value;
      if (p1.length < 12 || p1.length > 64) return '管理员密码需为 12–64 位';
      if (p1 !== p2) return '两次输入的密码不一致';
    }
    return '';
  }

  // --- test / summary / apply -------------------------------------------
  function buildRequest() {
    var db = state.database, cache = state.cache, storage = state.storage;
    var body = {
      database: {
        backend: db.backend,
        sqlite: { path: trim(db.sqlite.path), busy_timeout_ms: Number(db.sqlite.busy_timeout_ms || 5000), synchronous: db.sqlite.synchronous || 'FULL' },
        postgres: {
          host: trim(db.postgres.host), port: Number(db.postgres.port || 5432),
          db_name: trim(db.postgres.db_name), db_user: trim(db.postgres.db_user),
          password: db.postgres.password, ssl_mode: db.postgres.ssl_mode || 'disable',
          pool_min: Number(db.postgres.pool_min || 4), pool_max: Number(db.postgres.pool_max || 30)
        }
      },
      cache: {
        backend: cache.backend,
        redis: { addr: trim(cache.redis.addr), password: cache.redis.password, db: Number(cache.redis.db || 0) }
      },
      storage: {
        backend: storage.backend,
        local: { root_dir: trim(storage.local.root_dir) },
        s3: {
          endpoint: trim(storage.s3.endpoint), bucket: trim(storage.s3.bucket), region: trim(storage.s3.region),
          access_key: trim(storage.s3.access_key), secret_key: storage.s3.secret_key,
          use_path_style: !!storage.s3.use_path_style
        }
      }
    };
    return body;
  }

  function requireFieldsForTest() {
    for (var s = 1; s <= 4; s += 1) {
      var err = validateStep(s);
      if (err) return err;
    }
    return '';
  }

  $('#runTest').addEventListener('click', function () {
    var err = requireFieldsForTest();
    if (err) { alert(err); return; }
    var badge = $('#testBadge');
    badge.textContent = '测试中…'; badge.className = 'badge badge-muted';
    $('#testResults').innerHTML = '';
    var body = buildRequest();
    api('/api/v1/setup/test', { method: 'POST', body: body })
      .then(function (res) {
        state.testResult = res;
        badge.textContent = res.all_ok ? '全部通过' : '存在失败项';
        badge.className = 'badge ' + (res.all_ok ? 'badge-sage' : 'badge-danger');
        renderTestResults(res.results);
        renderSummary();
      })
      .catch(function (e) {
        badge.textContent = '测试失败'; badge.className = 'badge badge-danger';
        $('#testResults').innerHTML = '<div class="test-row is-bad"><span class="dot"></span><div><strong>' + esc(e.code || 'ERROR') + '</strong><p>' + esc(e.message) + '</p></div></div>';
      });
  });

  function renderTestResults(results) {
    var labels = { database: '数据库', cache: '缓存', storage: '对象存储' };
    var html = Object.keys(labels).map(function (key) {
      var r = results && results[key];
      if (!r) return '';
      return '<div class="test-row ' + (r.ok ? 'is-ok' : 'is-bad') + '"><span class="dot"></span><div>' +
        '<strong>' + labels[key] + ' · ' + esc(r.backend) + ' · ' + (r.ok ? '通过' : '失败') + ' · ' + esc(r.latency_ms) + 'ms</strong>' +
        '<p>' + esc(r.message || '') + '</p></div></div>';
    }).join('');
    $('#testResults').innerHTML = html || '<div class="test-row"><span class="dot"></span><div><strong>没有测试结果</strong></div></div>';
  }

  function renderSummary() {
    var body = buildRequest();
    var pg = body.database.postgres, redis = body.cache.redis, s3 = body.storage.s3;
    function kv(dt, dd) { return '<div><dt>' + esc(dt) + '</dt><dd>' + esc(dd == null || dd === '' ? '—' : dd) + '</dd></div>'; }
    var dbCard = body.database.backend === 'postgres'
      ? '<div class="summary-card"><h4>数据库 · postgres</h4><dl>' + kv('主机', pg.host + ':' + pg.port) + kv('库名', pg.db_name) + kv('用户', pg.db_user) + kv('密码', pg.password ? '已填写' : (state.database.postgres.password_configured ? '沿用现有' : '—')) + kv('SSL', pg.ssl_mode) + '</dl></div>'
      : '<div class="summary-card"><h4>数据库 · sqlite</h4><dl>' + kv('路径', body.database.sqlite.path) + kv('WAL', '开启') + kv('synchronous', body.database.sqlite.synchronous) + '</dl></div>';
    var cacheCard = body.cache.backend === 'redis'
      ? '<div class="summary-card"><h4>缓存 · redis</h4><dl>' + kv('地址', redis.addr) + kv('DB', redis.db) + kv('密码', redis.password ? '已填写' : (state.cache.redis.password_configured ? '沿用现有' : '无')) + '</dl></div>'
      : '<div class="summary-card"><h4>缓存 · none</h4><dl>' + kv('临时态', 'ephemeral_kv') + '</dl></div>';
    var storageCard = body.storage.backend === 's3'
      ? '<div class="summary-card"><h4>对象存储 · s3</h4><dl>' + kv('Endpoint', s3.endpoint) + kv('Bucket', s3.bucket || state.storage.s3.bucket_masked || '沿用现有') + kv('Region', s3.region) + kv('Access Key', s3.access_key || state.storage.s3.access_key_masked || '沿用现有') + kv('Secret', s3.secret_key ? '已填写' : (state.storage.s3.secret_configured ? '沿用现有' : '—')) + '</dl></div>'
      : '<div class="summary-card"><h4>对象存储 · local</h4><dl>' + kv('目录', body.storage.local.root_dir || '/data/media') + '</dl></div>';
    var adminCard = state.adminExists
      ? '<div class="summary-card"><h4>管理员</h4><dl>' + kv('处理方式', '沿用目标库现有管理员') + '</dl></div>'
      : '<div class="summary-card"><h4>管理员</h4><dl>' + kv('邮箱', trim($('#adminEmail').value)) + kv('名称', trim($('#adminName').value)) + kv('密码', '已设置') + '</dl></div>';
    $('#configSummary').innerHTML = dbCard + cacheCard + storageCard + adminCard;
  }

  $('#applyBtn').addEventListener('click', function () {
    clearError($('#applyError'));
    var err = requireFieldsForTest();
    if (err) { showError($('#applyError'), { message: err }); return; }
    var body = buildRequest();
    body.acknowledge_existing_data = !!$('#ackExisting').checked;
    var displayName = trim($('#displayName').value);
    if (displayName) body.display_name = displayName;
    if (!state.adminExists) {
      body.admin = {
        email: trim($('#adminEmail').value),
        name: trim($('#adminName').value),
        password: $('#adminPassword').value
      };
    }
    var btn = $('#applyBtn');
    btn.disabled = true; btn.textContent = '正在应用…';
    api('/api/v1/setup/apply', { method: 'POST', body: body })
      .then(function (res) {
        state.applied = true;
        $('#applyActions').hidden = true;
        var el = $('#applyResult');
        el.hidden = false;
        el.innerHTML = '<strong>设置已完成，需要重启宿主机服务。</strong>' +
          '<p>' + esc(res.message || '') + '</p>' +
          '<p>server_id <code>' + esc(res.server_id) + '</code> · 迁移版本 <code>' + esc(res.migration_version) + '</code> · 管理员：' +
          esc(res.admin_skipped_existing ? '沿用现有' : (res.admin_created ? '已创建' : '未变更')) + '</p>' +
          '<p>请用与启动时相同的 compose 文件重启，例如 <code>docker compose -f docker-compose.nas.yml restart server</code> 或 <code>docker compose restart server</code>；也可直接重启 dearbaby-server / dearbaby-server-nas 进程后访问管理后台。</p>';
        $$('.wizard-step').forEach(function (p) { p.hidden = Number(p.dataset.panel) !== 6; });
        $$('#stepper li').forEach(function (li) { li.classList.add('is-done'); li.classList.remove('is-active'); });
        $('#prevBtn').disabled = true;
        $('#nextBtn').hidden = true;
      })
      .catch(function (e) {
        showError($('#applyError'), e);
        btn.disabled = false; btn.textContent = '应用设置';
      });
  });

  loadIdentity();
  if (state.token) {
    loadOptions();
  }
})();
