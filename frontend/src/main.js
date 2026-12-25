import {
  initI18n,
  cycleLanguage,
  t
} from './i18n.js';
import {
  ClearCoreLogs,
  CloseWindow,
  Connect,
  CopyTracePathToClipboard,
  DeleteProfile,
  Disconnect,
  GetActiveProfile,
  GetAppMeta,
  GetDebugState,
  GetProfiles,
  GetRoutingConfig,
  GetRoutingPresets,
  GetStatus,
  GetTracePreview,
  ImportFromClipboard,
  ImportURI,
  MinimizeWindow,
  OpenTraceFile,
  OpenTracesFolder,
  SaveRoutingConfig,
  SaveTraceToDesktop,
  SelectAppExecutable,
  SelectProfile,
  SelectTraceFile,
  SetTraceOptions,
  SetWindowSize,
  ToggleMaximizeWindow,
  ValidateRoutingRule
} from '../wailsjs/go/main/App';

let isConnected = false;
let isConnecting = false;
let isDebugMode = false;
let currentMode = 'tun';
let stageTimer1 = null;
let stageTimer2 = null;
let errorTimer = null;
let toastTimer = null;
let isPollingStatus = false;

// DOM Elements
const shell = document.getElementById('appShell');
const debugShell = document.getElementById('debugShell');
const powerBtn = document.getElementById('powerBtn');
const statusTitle = document.getElementById('statusTitle');
const statusTitleText = statusTitle.querySelector('span:last-child');
const statusSub = document.getElementById('statusSub');
const downSpeed = document.getElementById('downSpeed');
const upSpeed = document.getElementById('upSpeed');
const nodePingVal = document.getElementById('nodePingVal');
const tabTun = document.getElementById('tabTun');
const tabProxy = document.getElementById('tabProxy');
const btnMinimize = document.getElementById('btnMinimize');
const btnClose = document.getElementById('btnClose');

// Node Card & Modal Elements
const nodeCard = document.getElementById('nodeCard');
const nodeFlag = document.getElementById('nodeFlag');
const nodeName = document.getElementById('nodeName');
const nodeMeta = document.getElementById('nodeMeta');
const btnQuickImport = document.getElementById('btnQuickImport');

const nodesModal = document.getElementById('nodesModal');
const btnCloseModal = document.getElementById('btnCloseModal');
const inputUri = document.getElementById('inputUri');
const btnImportSubmit = document.getElementById('btnImportSubmit');
const btnModalClipboard = document.getElementById('btnModalClipboard');
const profilesList = document.getElementById('profilesList');

const toastPill = document.getElementById('toastPill');
const toastMsg = document.getElementById('toastMsg');

// Routing Button Triggers
const btnRouting = document.getElementById('btnRouting');
const dbgBtnRouting = document.getElementById('dbgBtnRouting');

function escapeHtml(str) {
  return String(str ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function cleanError(err) {
  return String(err ?? '').replace(/^Error:\s*/i, '').trim();
}

function clearTimers() {
  if (stageTimer1) { clearTimeout(stageTimer1); stageTimer1 = null; }
  if (stageTimer2) { clearTimeout(stageTimer2); stageTimer2 = null; }
}

function showToast(msg, duration = 2400) {
  if (toastTimer) {
    clearTimeout(toastTimer);
    toastTimer = null;
  }
  toastMsg.textContent = msg;
  toastPill.classList.remove('hidden');
  toastTimer = setTimeout(() => {
    toastPill.classList.add('hidden');
  }, duration);
}

function setDisconnectedVisuals() {
  shell.classList.remove('connected', 'connecting', 'error-state');
  statusTitleText.textContent = t('status_disconnected');
  statusSub.textContent = t('status_ready');
  downSpeed.textContent = '0.0 KB/s';
  upSpeed.textContent = '0.0 KB/s';
  if (nodePingVal) nodePingVal.textContent = '—';
}

function setConnectedVisuals(mode, ping) {
  shell.classList.remove('connecting', 'error-state');
  shell.classList.add('connected');
  statusTitleText.textContent = t('status_protected');
  statusSub.textContent = mode === 'tun'
    ? 'Virtual TUN | WebRTC STUN'
    : 'System Proxy: 127.0.0.1:8080';
  if (nodePingVal) {
    nodePingVal.textContent = typeof ping === 'number' && ping > 0 ? `${ping} ms` : '—';
  }
}

// Update Active Node Card Display
async function updateNodeCard() {
  const dbgFlag = document.getElementById('dbgNodeFlag');
  const dbgName = document.getElementById('dbgNodeName');
  const dbgEndpoint = document.getElementById('dbgNodeEndpoint');
  try {
    const profile = await GetActiveProfile();
    if (profile && profile.server) {
      const flag = profile.flag || '⚡';
      const name = profile.name || 'Aetheria Node';
      const meta = `${profile.server} (${profile.obfs || 'WebRTC'})`;
      nodeFlag.textContent = flag;
      nodeName.textContent = name;
      nodeMeta.textContent = meta;
      if (dbgFlag) dbgFlag.textContent = flag;
      if (dbgName) dbgName.textContent = name;
      if (dbgEndpoint) dbgEndpoint.textContent = meta;
    } else {
      nodeFlag.textContent = '⚡';
      nodeName.textContent = t('node_none');
      nodeMeta.textContent = t('node_prompt');
      if (dbgFlag) dbgFlag.textContent = '🌐';
      if (dbgName) dbgName.textContent = t('node_none');
      if (dbgEndpoint) dbgEndpoint.textContent = t('node_prompt');
    }
  } catch (e) {
    nodeFlag.textContent = '⚡';
    nodeName.textContent = t('node_none');
    nodeMeta.textContent = t('node_prompt');
    if (dbgFlag) dbgFlag.textContent = '🌐';
    if (dbgName) dbgName.textContent = t('node_none');
    if (dbgEndpoint) dbgEndpoint.textContent = t('node_prompt');
  }
}

// Render Profiles in Modal (XSS-safe)
async function renderProfiles() {
  try {
    const profiles = await GetProfiles();
    profilesList.innerHTML = '';

    if (!profiles || profiles.length === 0) {
      profilesList.innerHTML = `<div style="text-align:center; padding:18px 8px; color:#64748b; font-size:11px;">${escapeHtml(t('modal_empty_profiles'))}</div>`;
      return;
    }

    profiles.forEach(p => {
      const card = document.createElement('div');
      card.className = `profile-card ${p.selected ? 'active' : ''}`;
      const safeName = escapeHtml(p.name || 'Aetheria Node');
      const safeFlag = escapeHtml(p.flag || '⚡');
      const safeObfs = escapeHtml(p.obfs || 'WebRTC');
      const safeServer = escapeHtml(p.server || '');

      card.innerHTML = `
        <div class="profile-main">
          <span class="profile-flag">${safeFlag}</span>
          <div class="profile-details">
            <div class="profile-name-row">
              <span class="profile-name" title="${safeName}">${safeName}</span>
              <span class="profile-obfs-tag">${safeObfs}</span>
            </div>
            <div class="profile-meta">${safeServer}</div>
          </div>
        </div>
        <div class="profile-right">
          ${p.selected ? '<div class="profile-active-badge" title="Active"></div>' : ''}
          ${profiles.length > 1 ? `
            <button class="profile-del-btn" type="button" title="${escapeHtml(t('rule_delete_title'))}">
              <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
                <polyline points="3 6 5 6 21 6"></polyline>
                <path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"></path>
              </svg>
            </button>
          ` : ''}
        </div>
      `;

      // Select profile
      card.addEventListener('click', async (e) => {
        if (e.target.closest('.profile-del-btn')) return;
        try {
          await SelectProfile(p.id);
          await updateNodeCard();
          await renderProfiles();
          showToast(t('toast_node_selected', p.name));
        } catch (err) {
          showToast(cleanError(err));
        }
      });

      // Delete profile
      const delBtn = card.querySelector('.profile-del-btn');
      if (delBtn) {
        delBtn.addEventListener('click', async (e) => {
          e.stopPropagation();
          try {
            await DeleteProfile(p.id);
            await updateNodeCard();
            await renderProfiles();
            showToast(t('toast_node_deleted'));
          } catch (err) {
            showToast(cleanError(err));
          }
        });
      }

      profilesList.appendChild(card);
    });
  } catch (e) {
    profilesList.innerHTML = `<div style="color:#f43f5e; font-size:11px; padding:10px;">${escapeHtml(t('modal_load_error', cleanError(e)))}</div>`;
  }
}

// Modal Toggle
function openModal() {
  nodesModal.classList.remove('hidden');
  renderProfiles();
}

function closeModal() {
  nodesModal.classList.add('hidden');
}

// Quick Import from Clipboard (Native Win32 -> fallback Navigator)
async function importFromClipboardAction() {
  try {
    const prof = await ImportFromClipboard();
    await updateNodeCard();
    if (!nodesModal.classList.contains('hidden')) {
      await renderProfiles();
    }
    showToast(t('toast_node_imported', prof.name));
    return true;
  } catch (e1) {
    if (navigator && navigator.clipboard && navigator.clipboard.readText) {
      try {
        const text = await navigator.clipboard.readText();
        const trimmed = (text || '').trim();
        if (trimmed.startsWith('aetheria://') || trimmed.startsWith('hy2://') || trimmed.startsWith('hysteria2://')) {
          const prof = await ImportURI(trimmed);
          await updateNodeCard();
          if (!nodesModal.classList.contains('hidden')) {
            await renderProfiles();
          }
          showToast(t('toast_node_imported', prof.name));
          return true;
        }
      } catch (e2) {}
    }
  }

  openModal();
  inputUri.focus();
  showToast(t('toast_paste_first'));
  return false;
}

// Manual URI Import
async function handleManualImport() {
  const raw = inputUri.value.trim();
  if (!raw) {
    showToast(t('toast_paste_prompt'));
    return;
  }

  try {
    const prof = await ImportURI(raw);
    inputUri.value = '';
    await updateNodeCard();
    await renderProfiles();
    showToast(t('toast_node_added', prof.name));
  } catch (err) {
    showToast(cleanError(err));
  }
}

// Wire Up Node Card & Modal Events
nodeCard.addEventListener('click', (e) => {
  if (e.target.closest('#btnQuickImport')) return;
  openModal();
});

btnQuickImport.addEventListener('click', (e) => {
  e.stopPropagation();
  importFromClipboardAction();
});

btnCloseModal.addEventListener('click', closeModal);
nodesModal.addEventListener('click', (e) => {
  if (e.target === nodesModal) closeModal();
});

btnImportSubmit.addEventListener('click', handleManualImport);
inputUri.addEventListener('keydown', (e) => {
  if (e.key === 'Enter') handleManualImport();
});

btnModalClipboard.addEventListener('click', importFromClipboardAction);

// Mode switcher
tabTun.addEventListener('click', () => {
  if (isConnecting || isConnected) return;
  currentMode = 'tun';
  tabTun.classList.add('active');
  tabProxy.classList.remove('active');
});

tabProxy.addEventListener('click', () => {
  if (isConnecting || isConnected) return;
  currentMode = 'proxy';
  tabProxy.classList.add('active');
  tabTun.classList.remove('active');
});

// Power Button
powerBtn.addEventListener('click', async () => {
  if (isConnecting) return;

  if (errorTimer) {
    clearTimeout(errorTimer);
    errorTimer = null;
  }

  if (!isConnected) {
    try {
      const active = await GetActiveProfile();
      if (!active || !active.server) {
        showToast(t('toast_paste_first'));
        openModal();
        return;
      }
    } catch (e) {
      showToast(t('toast_paste_first'));
      openModal();
      return;
    }

    isConnecting = true;
    clearTimers();
    shell.classList.remove('connected', 'error-state');
    shell.classList.add('connecting');
    statusTitleText.textContent = t('status_connecting');
    statusSub.textContent = t('status_stun');

    stageTimer1 = setTimeout(() => {
      if (isConnecting) {
        statusSub.textContent = currentMode === 'tun'
          ? t('status_starting_tun')
          : t('status_starting_proxy');
      }
    }, 450);

    stageTimer2 = setTimeout(() => {
      if (isConnecting) {
        statusSub.textContent = t('status_verifying');
      }
    }, 900);

    try {
      await Connect(currentMode);

      clearTimers();
      isConnecting = false;
      isConnected = true;
      setConnectedVisuals(currentMode, 0);
    } catch (err) {
      clearTimers();
      isConnecting = false;
      isConnected = false;

      shell.classList.remove('connecting', 'connected');
      shell.classList.add('error-state');
      statusTitleText.textContent = t('status_failed');
      statusSub.textContent = cleanError(err) || t('status_failed');

      errorTimer = setTimeout(() => {
        if (!isConnected && !isConnecting) {
          setDisconnectedVisuals();
        }
      }, 3500);
    }
  } else {
    clearTimers();
    try {
      await Disconnect();
    } catch (e) {
      showToast(t('toast_disconnect_error', cleanError(e)));
    }

    isConnected = false;
    isConnecting = false;
    setDisconnectedVisuals();
    currentSpeedBps = 0;
  }
});

// Window controls
btnMinimize.addEventListener('click', () => MinimizeWindow());
btnClose.addEventListener('click', () => CloseWindow());

// ============================================================
// ROUTING & PER-APP STUDIO CONTROLLER (Schema v2)
// ============================================================
const happSettingsShell = document.getElementById('happSettingsShell');
const btnHappBack = document.getElementById('btnHappBack');
const tabRoutingRules = document.getElementById('tabRoutingRules');
const tabPerApp = document.getElementById('tabPerApp');
const btnHappSave = document.getElementById('btnHappSave');
const btnHappMinimize = document.getElementById('btnHappMinimize');
const btnHappClose = document.getElementById('btnHappClose');

const pageRoutingMain = document.getElementById('pageRoutingMain');
const pagePerApp = document.getElementById('pagePerApp');

const radModeGlobal = document.getElementById('radModeGlobal');
const radModeRule = document.getElementById('radModeRule');
const radModeDirect = document.getElementById('radModeDirect');
const selRuleOrder = document.getElementById('selRuleOrder');
const routingPresetsGrid = document.getElementById('routingPresetsGrid');

const rulesCountBadge = document.getElementById('rulesCountBadge');
const ruleFilterGroup = document.getElementById('ruleFilterGroup');
const ruleInputType = document.getElementById('ruleInputType');
const ruleInputValue = document.getElementById('ruleInputValue');
const ruleInputAction = document.getElementById('ruleInputAction');
const ruleInputComment = document.getElementById('ruleInputComment');
const btnRuleSubmit = document.getElementById('btnRuleSubmit');
const btnRuleCancelEdit = document.getElementById('btnRuleCancelEdit');
const ruleValidationError = document.getElementById('ruleValidationError');
const ruleBlockNote = document.getElementById('ruleBlockNote');
const routingRulesList = document.getElementById('routingRulesList');

const radAppDefault = document.getElementById('radAppDefault');
const radAppDirect = document.getElementById('radAppDirect');
const happAppList = document.getElementById('happAppList');
const btnPickAppFile = document.getElementById('btnPickAppFile');
const inputManualApp = document.getElementById('inputManualApp');
const btnManualAddApp = document.getElementById('btnManualAddApp');

let routingPresetsCatalog = [];
let routingRuleFilter = 'all';
let editingRuleId = null;

let routingState = {
  version: 2,
  mode: 'global',
  ruleOrder: 'block_direct_proxy',
  presets: ['lan'],
  rules: [],
  perAppMode: 'default',
  selectedApps: []
};

function generateRuleId() {
  if (window.crypto && typeof window.crypto.randomUUID === 'function') {
    return window.crypto.randomUUID();
  }
  return `rule-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

function getPresetLocalizedName(preset) {
  const key = `preset_${preset.id}_name`;
  const val = t(key);
  return val !== key ? val : (preset.name || preset.id);
}

function getPresetLocalizedDesc(preset) {
  const key = `preset_${preset.id}_desc`;
  const val = t(key);
  return val !== key ? val : (preset.description || '');
}

function syncRadioCardClasses() {
  document.querySelectorAll('.mode-select-card').forEach(card => {
    const input = card.querySelector('input[type="radio"]');
    card.classList.toggle('selected', !!(input && input.checked));
  });
}

function updateBlockNoteVisibility() {
  if (!ruleBlockNote) return;
  const hasBlockRule = (routingState.rules || []).some(r => r.action === 'block' && r.enabled);
  const selectingBlock = ruleInputAction && ruleInputAction.value === 'block';
  ruleBlockNote.classList.toggle('hidden', !(hasBlockRule || selectingBlock));
}

function showRuleError(msg) {
  if (!ruleValidationError) return;
  if (!msg) {
    ruleValidationError.textContent = '';
    ruleValidationError.classList.add('hidden');
    return;
  }
  ruleValidationError.textContent = msg;
  ruleValidationError.classList.remove('hidden');
}

function resetRuleForm() {
  editingRuleId = null;
  if (ruleInputType) ruleInputType.value = 'domain';
  if (ruleInputValue) ruleInputValue.value = '';
  if (ruleInputAction) ruleInputAction.value = 'direct';
  if (ruleInputComment) ruleInputComment.value = '';
  if (btnRuleSubmit) btnRuleSubmit.textContent = t('rule_add_btn');
  if (btnRuleCancelEdit) btnRuleCancelEdit.classList.add('hidden');
  showRuleError('');
  updateBlockNoteVisibility();
}

function startEditRule(rule) {
  editingRuleId = rule.id;
  if (ruleInputType) ruleInputType.value = rule.type || 'domain';
  if (ruleInputValue) ruleInputValue.value = rule.value || '';
  if (ruleInputAction) ruleInputAction.value = rule.action || 'direct';
  if (ruleInputComment) ruleInputComment.value = rule.comment || '';
  if (btnRuleSubmit) btnRuleSubmit.textContent = t('rule_update_btn');
  if (btnRuleCancelEdit) btnRuleCancelEdit.classList.remove('hidden');
  showRuleError('');
  updateBlockNoteVisibility();
  ruleInputValue?.focus();
}

function renderPresets() {
  if (!routingPresetsGrid) return;
  routingPresetsGrid.innerHTML = '';

  if (!routingPresetsCatalog || routingPresetsCatalog.length === 0) {
    routingPresetsGrid.innerHTML = `<div class="aeth-empty-box">${escapeHtml(t('presets_empty'))}</div>`;
    return;
  }

  const activeSet = new Set(routingState.presets || []);
  routingPresetsCatalog.forEach(preset => {
    const enabled = activeSet.has(preset.id);
    const card = document.createElement('div');
    card.className = `aeth-preset-card ${enabled ? 'enabled' : ''}`;
    const name = getPresetLocalizedName(preset);
    const desc = getPresetLocalizedDesc(preset);
    const stats = t('preset_stats', Number(preset.domainCount) || 0, Number(preset.cidrCount) || 0);

    card.innerHTML = `
      <div class="aeth-preset-info">
        <div class="aeth-preset-name">${escapeHtml(name)}</div>
        <div class="aeth-preset-desc">${escapeHtml(desc)}</div>
        <div class="aeth-preset-stats">${escapeHtml(stats)}</div>
      </div>
      <label class="switch switch-sm">
        <input type="checkbox" ${enabled ? 'checked' : ''} aria-label="${escapeHtml(name)}">
        <span class="slider round"></span>
      </label>
    `;

    const chk = card.querySelector('input[type="checkbox"]');
    chk.addEventListener('change', () => {
      const set = new Set(routingState.presets || []);
      if (chk.checked) set.add(preset.id);
      else set.delete(preset.id);
      routingState.presets = Array.from(set);
      card.classList.toggle('enabled', chk.checked);
    });

    routingPresetsGrid.appendChild(card);
  });
}

function renderRoutingRules() {
  if (!routingRulesList) return;
  const allRules = Array.isArray(routingState.rules) ? routingState.rules : [];
  if (rulesCountBadge) {
    rulesCountBadge.textContent = t('rules_count', allRules.length);
  }
  updateBlockNoteVisibility();

  const filtered = allRules.filter(r => {
    if (routingRuleFilter === 'all') return true;
    return r.action === routingRuleFilter;
  });

  routingRulesList.innerHTML = '';
  if (filtered.length === 0) {
    routingRulesList.innerHTML = `<div class="aeth-empty-box">${escapeHtml(t('rule_empty'))}</div>`;
    return;
  }

  filtered.forEach(rule => {
    const row = document.createElement('div');
    row.className = `aeth-rule-row ${rule.enabled ? '' : 'disabled'}`;

    const action = rule.action === 'proxy' || rule.action === 'block' ? rule.action : 'direct';
    const actionLabel = action.toUpperCase();
    const typeKey = `rule_type_${rule.type}`;
    const typeLabel = t(typeKey) !== typeKey ? t(typeKey) : rule.type;

    row.innerHTML = `
      <div class="aeth-rule-left">
        <label class="switch switch-sm" title="${escapeHtml(t('rule_toggle_title'))}">
          <input type="checkbox" ${rule.enabled ? 'checked' : ''}>
          <span class="slider round"></span>
        </label>
        <span class="aeth-tag tag-${action}">${escapeHtml(actionLabel)}</span>
        <span class="aeth-rule-type-pill">${escapeHtml(typeLabel)}</span>
        <div class="aeth-rule-texts">
          <span class="aeth-rule-val" title="${escapeHtml(rule.value)}">${escapeHtml(rule.value)}</span>
          ${rule.comment ? `<span class="aeth-rule-comment-text" title="${escapeHtml(rule.comment)}">${escapeHtml(rule.comment)}</span>` : ''}
        </div>
      </div>
      <div class="aeth-rule-actions">
        <button type="button" class="btn-rule-icon btn-rule-edit" title="${escapeHtml(t('rule_edit_title'))}">
          <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
            <path d="M12 20h9"></path>
            <path d="M16.5 3.5a2.121 2.121 0 0 1 3 3L7 19l-4 1 1-4L16.5 3.5z"></path>
          </svg>
        </button>
        <button type="button" class="btn-rule-icon danger btn-rule-del" title="${escapeHtml(t('rule_delete_title'))}">
          <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
            <polyline points="3 6 5 6 21 6"></polyline>
            <path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"></path>
          </svg>
        </button>
      </div>
    `;

    const chk = row.querySelector('input[type="checkbox"]');
    chk.addEventListener('change', () => {
      rule.enabled = chk.checked;
      row.classList.toggle('disabled', !rule.enabled);
      updateBlockNoteVisibility();
    });

    row.querySelector('.btn-rule-edit').addEventListener('click', () => startEditRule(rule));
    row.querySelector('.btn-rule-del').addEventListener('click', () => {
      routingState.rules = routingState.rules.filter(r => r.id !== rule.id);
      if (editingRuleId === rule.id) resetRuleForm();
      renderRoutingRules();
      showToast(t('toast_rule_deleted'));
    });

    routingRulesList.appendChild(row);
  });
}

async function handleRuleSubmit() {
  const type = ruleInputType ? ruleInputType.value : 'domain';
  const value = ruleInputValue ? ruleInputValue.value.trim() : '';
  const action = ruleInputAction ? ruleInputAction.value : 'direct';
  const comment = ruleInputComment ? ruleInputComment.value.trim() : '';

  if (!value) {
    showRuleError(t('rule_value_required'));
    ruleInputValue?.focus();
    return;
  }

  const candidate = {
    id: editingRuleId || generateRuleId(),
    type,
    value,
    action,
    enabled: true,
    comment
  };

  if (typeof ValidateRoutingRule === 'function') {
    try {
      await ValidateRoutingRule(candidate);
    } catch (err) {
      showRuleError(cleanError(err));
      return;
    }
  }

  const duplicate = routingState.rules.some(r =>
    r.id !== editingRuleId &&
    r.type === candidate.type &&
    r.action === candidate.action &&
    String(r.value || '').trim().toLowerCase() === candidate.value.toLowerCase()
  );
  if (duplicate) {
    showRuleError(t('toast_rule_exists'));
    return;
  }

  if (editingRuleId) {
    const idx = routingState.rules.findIndex(r => r.id === editingRuleId);
    if (idx !== -1) {
      candidate.enabled = routingState.rules[idx].enabled;
      routingState.rules[idx] = candidate;
    }
    showToast(t('toast_rule_updated'));
  } else {
    routingState.rules.unshift(candidate);
    showToast(t('toast_rule_added'));
  }

  resetRuleForm();
  renderRoutingRules();
}

function renderHappApps() {
  if (!happAppList) return;
  happAppList.innerHTML = '';
  const apps = Array.isArray(routingState.selectedApps) ? routingState.selectedApps : [];
  if (apps.length === 0) {
    happAppList.innerHTML = `<div class="aeth-empty-box">${escapeHtml(t('apps_empty'))}</div>`;
    return;
  }

  apps.forEach((app, idx) => {
    const card = document.createElement('div');
    card.className = 'app-card-item';
    card.innerHTML = `
      <div class="app-card-left">
        <div class="app-card-icon">
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
            <rect x="4" y="4" width="16" height="16" rx="2" ry="2"></rect>
            <rect x="9" y="9" width="6" height="6"></rect>
          </svg>
        </div>
        <div class="app-card-info">
          <div class="app-card-title">${escapeHtml(app.name || 'Application')}</div>
          <div class="app-card-path" title="${escapeHtml(app.path || '')}">${escapeHtml(app.path || app.name)}</div>
        </div>
      </div>
      <button class="btn-app-del" type="button" data-idx="${idx}" title="${escapeHtml(t('rule_delete_title'))}">
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3">
          <line x1="18" y1="6" x2="6" y2="18"></line>
          <line x1="6" y1="6" x2="18" y2="18"></line>
        </svg>
      </button>
    `;

    card.querySelector('.btn-app-del').addEventListener('click', (e) => {
      e.stopPropagation();
      routingState.selectedApps.splice(idx, 1);
      renderHappApps();
    });

    happAppList.appendChild(card);
  });
}

function addAppUnique(name, path) {
  const cleanName = String(name || '').trim();
  const cleanPath = String(path || cleanName).trim();
  if (!cleanName) return false;

  const key = cleanName.toLowerCase();
  const exists = routingState.selectedApps.some(a =>
    String(a.name || '').trim().toLowerCase() === key ||
    String(a.path || '').trim().toLowerCase() === cleanPath.toLowerCase()
  );
  if (exists) {
    showToast(t('toast_app_exists', cleanName));
    return false;
  }

  routingState.selectedApps.push({ name: cleanName, path: cleanPath });
  renderHappApps();
  showToast(t('toast_app_added', cleanName));
  return true;
}

async function openHappSettings() {
  try {
    const [cfg, presets] = await Promise.all([
      GetRoutingConfig().catch(() => null),
      GetRoutingPresets().catch(() => [])
    ]);

    if (Array.isArray(presets)) {
      routingPresetsCatalog = presets;
    }

    if (cfg) {
      routingState = {
        version: 2,
        mode: ['global', 'rule', 'direct'].includes(cfg.mode) ? cfg.mode : 'global',
        ruleOrder: ['block_direct_proxy', 'block_proxy_direct'].includes(cfg.ruleOrder)
          ? cfg.ruleOrder
          : 'block_direct_proxy',
        presets: Array.isArray(cfg.presets) ? [...cfg.presets] : ['lan'],
        rules: Array.isArray(cfg.rules) ? cfg.rules.map(r => ({
          id: r.id || generateRuleId(),
          type: r.type || 'domain',
          value: r.value || '',
          action: r.action || 'direct',
          enabled: r.enabled !== false,
          comment: r.comment || ''
        })) : [],
        perAppMode: cfg.perAppMode === 'direct' ? 'direct' : 'default',
        selectedApps: Array.isArray(cfg.selectedApps) ? cfg.selectedApps.map(a => ({
          name: a.name || '',
          path: a.path || a.name || ''
        })) : []
      };
    }
  } catch (e) {
    console.error('Error fetching routing config:', e);
  }

  if (radModeRule) radModeRule.checked = routingState.mode === 'rule';
  if (radModeDirect) radModeDirect.checked = routingState.mode === 'direct';
  if (radModeGlobal) radModeGlobal.checked = routingState.mode === 'global';

  if (selRuleOrder) selRuleOrder.value = routingState.ruleOrder;

  if (radAppDirect) radAppDirect.checked = routingState.perAppMode === 'direct';
  if (radAppDefault) radAppDefault.checked = routingState.perAppMode !== 'direct';

  syncRadioCardClasses();
  resetRuleForm();
  renderPresets();
  renderRoutingRules();
  renderHappApps();

  pageRoutingMain.classList.remove('hidden');
  pagePerApp.classList.add('hidden');
  tabRoutingRules.classList.add('active');
  tabPerApp.classList.remove('active');

  try {
    await SetWindowSize(860, 650);
  } catch (_) {}

  shell.classList.add('hidden');
  if (debugShell) debugShell.classList.add('hidden');
  happSettingsShell.classList.remove('hidden');
}

async function closeHappSettings() {
  happSettingsShell.classList.add('hidden');
  if (isDebugMode && debugShell) {
    debugShell.classList.remove('hidden');
    try {
      await SetWindowSize(1140, 760);
    } catch (_) {}
  } else {
    shell.classList.remove('hidden');
    try {
      await SetWindowSize(380, 590);
    } catch (_) {}
    resizeSpeedCanvas();
  }
}

async function saveHappSettings() {
  if (radModeRule && radModeRule.checked) routingState.mode = 'rule';
  else if (radModeDirect && radModeDirect.checked) routingState.mode = 'direct';
  else routingState.mode = 'global';

  routingState.ruleOrder = selRuleOrder ? selRuleOrder.value : 'block_direct_proxy';
  routingState.perAppMode = radAppDirect && radAppDirect.checked ? 'direct' : 'default';
  routingState.version = 2;

  try {
    await SaveRoutingConfig(routingState);
    showToast(t('toast_routing_saved'));
    if (isConnected) {
      setTimeout(() => {
        showToast(t('toast_reconnect_apply'));
      }, 1400);
    }
  } catch (err) {
    showToast(t('toast_save_error', cleanError(err)), 3600);
  }
}

// Wire up Routing Studio Event Listeners
if (btnRouting) btnRouting.addEventListener('click', openHappSettings);
if (dbgBtnRouting) dbgBtnRouting.addEventListener('click', openHappSettings);
if (btnHappBack) btnHappBack.addEventListener('click', closeHappSettings);
if (btnHappClose) btnHappClose.addEventListener('click', () => CloseWindow());
if (btnHappMinimize) btnHappMinimize.addEventListener('click', () => MinimizeWindow());
if (btnHappSave) btnHappSave.addEventListener('click', saveHappSettings);

[radModeGlobal, radModeRule, radModeDirect, radAppDefault, radAppDirect].forEach(el => {
  if (el) el.addEventListener('change', syncRadioCardClasses);
});

if (tabRoutingRules) {
  tabRoutingRules.addEventListener('click', () => {
    tabRoutingRules.classList.add('active');
    tabPerApp.classList.remove('active');
    pagePerApp.classList.add('hidden');
    pageRoutingMain.classList.remove('hidden');
  });
}

if (tabPerApp) {
  tabPerApp.addEventListener('click', () => {
    tabPerApp.classList.add('active');
    tabRoutingRules.classList.remove('active');
    pageRoutingMain.classList.add('hidden');
    pagePerApp.classList.remove('hidden');
  });
}

if (ruleFilterGroup) {
  ruleFilterGroup.querySelectorAll('.aeth-filter-chip').forEach(btn => {
    btn.addEventListener('click', () => {
      routingRuleFilter = btn.dataset.ruleFilter || 'all';
      ruleFilterGroup.querySelectorAll('.aeth-filter-chip').forEach(b => b.classList.toggle('active', b === btn));
      renderRoutingRules();
    });
  });
}

if (ruleInputAction) {
  ruleInputAction.addEventListener('change', updateBlockNoteVisibility);
}

if (btnRuleSubmit) btnRuleSubmit.addEventListener('click', handleRuleSubmit);
if (btnRuleCancelEdit) btnRuleCancelEdit.addEventListener('click', resetRuleForm);
if (ruleInputValue) {
  ruleInputValue.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') handleRuleSubmit();
  });
}
if (ruleInputComment) {
  ruleInputComment.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') handleRuleSubmit();
  });
}

if (btnPickAppFile) {
  btnPickAppFile.addEventListener('click', async () => {
    try {
      const path = await SelectAppExecutable();
      if (path && path.trim().length > 0) {
        const full = path.trim();
        const base = full.split(/[\\/]/).pop() || 'app.exe';
        addAppUnique(base, full);
      }
    } catch (e) {
      showToast(cleanError(e));
    }
  });
}

function handleAddManualApp() {
  if (!inputManualApp) return;
  let val = inputManualApp.value.trim();
  if (!val) return;
  if (!val.toLowerCase().endsWith('.exe')) val += '.exe';
  if (addAppUnique(val, val)) {
    inputManualApp.value = '';
  }
}

if (btnManualAddApp) btnManualAddApp.addEventListener('click', handleAddManualApp);
if (inputManualApp) {
  inputManualApp.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') handleAddManualApp();
  });
}

// Telemetry Polling (with overlap guard)
setInterval(async () => {
  if (isDebugMode || isConnecting || isPollingStatus) return;
  isPollingStatus = true;

  try {
    const status = await GetStatus();
    if (status.connected) {
      if (!isConnected) {
        isConnected = true;
        if (status.mode === 'proxy') {
          tabProxy.classList.add('active');
          tabTun.classList.remove('active');
          currentMode = 'proxy';
        } else {
          tabTun.classList.add('active');
          tabProxy.classList.remove('active');
          currentMode = 'tun';
        }
      }
      setConnectedVisuals(status.mode || currentMode, status.ping);
      downSpeed.textContent = status.downSpeed || '0.0 KB/s';
      upSpeed.textContent = status.upSpeed || '0.0 KB/s';
      const down = (typeof status.downBps === 'number' && status.downBps > 0)
        ? status.downBps
        : parseSpeedToBps(status.downSpeed);
      const up = (typeof status.upBps === 'number' && status.upBps > 0)
        ? status.upBps
        : parseSpeedToBps(status.upSpeed);
      currentSpeedBps = down + up;
    } else if (isConnected) {
      isConnected = false;
      setDisconnectedVisuals();
      currentSpeedBps = 0;
    }
  } catch (e) {
  } finally {
    isPollingStatus = false;
  }
}, 1000);

// Real Network Traffic Bandwidth Waveform
const canvas = document.getElementById('speedChart');
const ctx = canvas.getContext('2d');
let width = 0;
let height = 0;

function resizeSpeedCanvas() {
  if (!canvas || canvas.offsetWidth <= 0 || canvas.offsetHeight <= 0) return;
  const dpr = window.devicePixelRatio || 1;
  width = canvas.width = canvas.offsetWidth * dpr;
  height = canvas.height = canvas.offsetHeight * dpr;
}

resizeSpeedCanvas();
window.addEventListener('resize', resizeSpeedCanvas);

function parseSpeedToBps(speedStr) {
  if (!speedStr || typeof speedStr !== 'string') return 0;
  const parts = speedStr.trim().split(/\s+/);
  if (parts.length < 2) return 0;
  const val = parseFloat(parts[0]);
  if (isNaN(val) || val <= 0) return 0;
  const unit = parts[1].toUpperCase();
  if (unit.startsWith('GB')) return val * 1024 * 1024 * 1024;
  if (unit.startsWith('MB')) return val * 1024 * 1024;
  if (unit.startsWith('KB')) return val * 1024;
  if (unit.startsWith('B')) return val;
  return val;
}

const points = Array.from({ length: 32 }, () => 0);
let currentSpeedBps = 0;
let currentAmp = 0;
let dynamicMaxBps = 250 * 1024;

setInterval(() => {
  if (!isConnected) {
    currentAmp = Math.max(0, currentAmp * 0.7 - 0.5);
    points.push(currentAmp);
    points.shift();
    return;
  }

  if (currentSpeedBps < 500) {
    currentAmp = Math.max(2, currentAmp * 0.75);
    points.push(currentAmp);
    points.shift();
    return;
  }

  if (currentSpeedBps > dynamicMaxBps) {
    dynamicMaxBps = currentSpeedBps * 1.15;
  } else {
    dynamicMaxBps = Math.max(250 * 1024, dynamicMaxBps * 0.992);
  }

  const ratio = Math.min(1.0, currentSpeedBps / dynamicMaxBps);
  const visualRatio = Math.pow(ratio, 0.75);
  const targetAmp = Math.max(4, visualRatio * height * 0.85);

  currentAmp += (targetAmp - currentAmp) * 0.35;
  const microJitter = (Math.random() - 0.5) * Math.min(3, currentAmp * 0.08);
  points.push(Math.max(2, currentAmp + microJitter));
  points.shift();
}, 100);

function renderWave() {
  if (width > 0 && height > 0) {
    ctx.clearRect(0, 0, width, height);

    ctx.beginPath();
    const step = width / (points.length - 1);
    ctx.moveTo(0, height);

    for (let i = 0; i < points.length; i++) {
      const x = i * step;
      const y = height - points[i];
      if (i === 0) ctx.lineTo(x, y);
      else {
        const prevX = (i - 1) * step;
        const prevY = height - points[i - 1];
        const cx = (prevX + x) / 2;
        ctx.bezierCurveTo(cx, prevY, cx, y, x, y);
      }
    }

    ctx.lineTo(width, height);
    ctx.closePath();

    const gradient = ctx.createLinearGradient(0, 0, 0, height);
    gradient.addColorStop(0, isConnected ? 'rgba(16, 185, 129, 0.35)' : 'rgba(255, 255, 255, 0.03)');
    gradient.addColorStop(1, 'rgba(0, 0, 0, 0)');
    ctx.fillStyle = gradient;
    ctx.fill();

    ctx.beginPath();
    for (let i = 0; i < points.length; i++) {
      const x = i * step;
      const y = height - points[i];
      if (i === 0) ctx.moveTo(x, y);
      else {
        const prevX = (i - 1) * step;
        const prevY = height - points[i - 1];
        const cx = (prevX + x) / 2;
        ctx.bezierCurveTo(cx, prevY, cx, y, x, y);
      }
    }
    ctx.strokeStyle = isConnected ? '#34d399' : 'rgba(255, 255, 255, 0.12)';
    ctx.lineWidth = 2 * (window.devicePixelRatio || 1);
    ctx.stroke();
  }

  requestAnimationFrame(renderWave);
}

// ============================================================
// DEBUG STUDIO EDITION CONTROLLER
// ============================================================
function formatBytes(n) {
  const v = Number(n) || 0;
  if (v < 1024) return `${v} B`;
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB`;
  return `${(v / (1024 * 1024)).toFixed(2)} MB`;
}

function protoClassName(proto) {
  const p = String(proto || '').toUpperCase();
  if (p.includes('STUN')) return 'dbg-proto-stun';
  if (p.includes('DTLS')) return 'dbg-proto-dtls';
  if (p.includes('OPUS')) return 'dbg-proto-opus';
  if (p.includes('VP8')) return 'dbg-proto-vp8';
  if (p.includes('SRTCP')) return 'dbg-proto-srtcp';
  return 'dbg-proto-dtls';
}

function matchesPacketFilter(pkt, filter) {
  if (filter === 'all') return true;
  const p = String(pkt.proto || '').toUpperCase();
  if (filter === 'control') return p.includes('STUN') || p.includes('DTLS');
  if (filter === 'opus') return p.includes('OPUS');
  if (filter === 'vp8') return p.includes('VP8');
  if (filter === 'srtcp') return p.includes('SRTCP');
  return true;
}

async function initDebugStudio(initialMeta) {
  if (!debugShell) return;

  isDebugMode = true;
  document.body.classList.add('debug-mode');
  shell.classList.add('hidden');
  debugShell.classList.remove('hidden');
  document.title = 'Aetheria Debug Studio';

  let dbgMode = initialMeta?.activeMode || 'tun';
  let dbgActiveTab = 'packets';
  let dbgPacketFilter = 'all';
  let dbgConnecting = false;
  let dbgIsUp = false;
  let isPollingDebug = false;
  let dismissedErrorMsg = '';
  let lastDumpKey = '';
  let lastLogsKey = '';
  let lastCoreLogs = [];
  let lastTraceState = null;

  const coreBadgeEl = document.getElementById('dbgCoreBadge');
  const connPillEl = document.getElementById('dbgConnPill');
  const connTextEl = document.getElementById('dbgConnText');
  const modeTagEl = document.getElementById('dbgModeTag');
  const connectBtnEl = document.getElementById('dbgConnectBtn');
  const connectTextEl = document.getElementById('dbgConnectText');
  const errorBannerEl = document.getElementById('dbgErrorBanner');
  const errorTextEl = document.getElementById('dbgErrorText');
  const closeErrBtnEl = document.getElementById('dbgBtnCloseErr');
  const statDownEl = document.getElementById('dbgStatDown');
  const statUpEl = document.getElementById('dbgStatUp');
  const statTimeEl = document.getElementById('dbgStatTime');
  const traceToggleEl = document.getElementById('dbgTraceToggle');
  const maxPacketsEl = document.getElementById('dbgMaxPackets');
  const tracePathEl = document.getElementById('dbgTracePath');
  const savedCountEl = document.getElementById('dbgSavedCount');
  const savedTracesEl = document.getElementById('dbgSavedTraces');
  const packetsBodyEl = document.getElementById('dbgPacketsBody');
  const filterCountEl = document.getElementById('dbgFilterCount');
  const dumpPreEl = document.getElementById('dbgDumpPre');
  const logsListEl = document.getElementById('dbgLogsList');

  const stageStun = document.getElementById('dbgStageStun');
  const stageCh = document.getElementById('dbgStageCh');
  const stageHvr = document.getElementById('dbgStageHvr');
  const stageCert = document.getElementById('dbgStageCert');
  const stageSrtp = document.getElementById('dbgStageSrtp');

  const kpiPackets = document.getElementById('dbgKpiPackets');
  const kpiBytes = document.getElementById('dbgKpiBytes');
  const kpiMedia = document.getElementById('dbgKpiMedia');
  const kpiEntropy = document.getElementById('dbgKpiEntropy');
  const kpiDuration = document.getElementById('dbgKpiDuration');

  const packetFiltersBar = document.getElementById('dbgPacketFilters');
  const dumpToolsBar = document.getElementById('dbgDumpTools');
  const logsToolsBar = document.getElementById('dbgLogsTools');
  const panePackets = document.getElementById('dbgPanePackets');
  const paneDump = document.getElementById('dbgPaneDump');
  const paneLogs = document.getElementById('dbgPaneLogs');

  if (traceToggleEl) traceToggleEl.checked = initialMeta?.traceEnabled !== false;
  if (maxPacketsEl && initialMeta?.traceMaxPackets !== undefined) {
    maxPacketsEl.value = String(initialMeta.traceMaxPackets);
  }
  if (coreBadgeEl && initialMeta?.coreBinaryPath) {
    coreBadgeEl.textContent = `core: ${initialMeta.coreBinaryPath}`;
  }

  document.getElementById('dbgBtnMin')?.addEventListener('click', () => MinimizeWindow());
  document.getElementById('dbgBtnMax')?.addEventListener('click', () => ToggleMaximizeWindow());
  document.getElementById('dbgBtnClose')?.addEventListener('click', () => CloseWindow());
  document.getElementById('dbgNodeCard')?.addEventListener('click', () => openModal());

  function showErrorBanner(msg) {
    if (!errorBannerEl || !errorTextEl) return;
    dismissedErrorMsg = '';
    errorTextEl.textContent = msg;
    errorBannerEl.classList.remove('hidden');
  }

  function hideErrorBanner() {
    if (!errorBannerEl) return;
    errorBannerEl.classList.add('hidden');
  }

  closeErrBtnEl?.addEventListener('click', () => {
    if (errorTextEl) dismissedErrorMsg = errorTextEl.textContent || '';
    hideErrorBanner();
  });

  document.querySelectorAll('.dbg-mode-tab').forEach((btn) => {
    btn.addEventListener('click', () => {
      if (dbgIsUp || dbgConnecting) return;
      dbgMode = btn.dataset.dbgMode === 'proxy' ? 'proxy' : 'tun';
      document.querySelectorAll('.dbg-mode-tab').forEach((b) => b.classList.toggle('active', b === btn));
      if (modeTagEl) modeTagEl.textContent = dbgMode.toUpperCase();
    });
  });

  async function syncTraceOptions() {
    const enabled = !!traceToggleEl?.checked;
    const rawVal = maxPacketsEl?.value;
    const maxPkt = rawVal === undefined ? 3000 : parseInt(rawVal, 10);
    await SetTraceOptions(enabled, Number.isNaN(maxPkt) ? 3000 : maxPkt);
    showToast(enabled ? t('toast_tracer_on') : t('toast_tracer_off'));
  }

  traceToggleEl?.addEventListener('change', syncTraceOptions);
  maxPacketsEl?.addEventListener('change', syncTraceOptions);

  tracePathEl?.addEventListener('click', async () => {
    const p = tracePathEl.dataset.fullPath || '';
    if (!p) return;
    try {
      await CopyTracePathToClipboard();
      showToast(t('toast_path_copied'));
    } catch (_) {
      try {
        await navigator.clipboard.writeText(p);
        showToast(t('toast_path_copied'));
      } catch (__) {
        showToast(t('toast_copy_failed'));
      }
    }
  });

  document.getElementById('dbgBtnOpenLog')?.addEventListener('click', async () => {
    try {
      await OpenTraceFile('');
    } catch (e) {
      showToast(t('toast_open_dump_empty'));
    }
  });

  document.getElementById('dbgBtnOpenFullDump')?.addEventListener('click', async () => {
    try {
      await OpenTraceFile('');
    } catch (e) {
      showToast(t('toast_dump_missing'));
    }
  });

  document.getElementById('dbgBtnOpenFolder')?.addEventListener('click', async () => {
    try {
      await OpenTracesFolder();
    } catch (e) {
      showToast(t('toast_folder_failed'));
    }
  });

  document.getElementById('dbgBtnSaveDesktop')?.addEventListener('click', async () => {
    try {
      const dst = await SaveTraceToDesktop('');
      showToast(t('toast_saved_desktop', dst));
    } catch (e) {
      showToast(t('toast_save_desktop_failed'));
    }
  });

  async function refreshDumpPreview(force = false) {
    if (!lastTraceState?.traceFile) return;
    const key = `${lastTraceState.traceFile}:${lastTraceState.fileSizeBytes}:${lastTraceState.capturedPackets}`;
    if (!force && key === lastDumpKey) return;
    lastDumpKey = key;
    try {
      const txt = await GetTracePreview(180000);
      if (dumpPreEl && txt) {
        dumpPreEl.textContent = txt;
      }
    } catch (_) {}
  }

  document.getElementById('dbgBtnRefreshDump')?.addEventListener('click', () => refreshDumpPreview(true));
  document.getElementById('dbgBtnCopyDump')?.addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(dumpPreEl?.textContent || '');
      showToast(t('toast_dump_copied'));
    } catch (_) {
      showToast(t('toast_copy_failed'));
    }
  });

  document.getElementById('dbgBtnClearLogs')?.addEventListener('click', async () => {
    await ClearCoreLogs();
    lastLogsKey = '';
    await pollDebugState();
  });

  document.querySelectorAll('.dbg-tab').forEach((btn) => {
    btn.addEventListener('click', () => {
      dbgActiveTab = btn.dataset.dbgTab || 'packets';
      document.querySelectorAll('.dbg-tab').forEach((b) => b.classList.toggle('active', b === btn));
      panePackets?.classList.toggle('hidden', dbgActiveTab !== 'packets');
      paneDump?.classList.toggle('hidden', dbgActiveTab !== 'dump');
      paneLogs?.classList.toggle('hidden', dbgActiveTab !== 'logs');
      packetFiltersBar?.classList.toggle('hidden', dbgActiveTab !== 'packets');
      dumpToolsBar?.classList.toggle('hidden', dbgActiveTab !== 'dump');
      logsToolsBar?.classList.toggle('hidden', dbgActiveTab !== 'logs');
      if (dbgActiveTab === 'dump') refreshDumpPreview(true);
    });
  });

  document.querySelectorAll('.dbg-filter').forEach((btn) => {
    btn.addEventListener('click', () => {
      dbgPacketFilter = btn.dataset.filter || 'all';
      document.querySelectorAll('.dbg-filter').forEach((b) => b.classList.toggle('active', b === btn));
      if (lastTraceState) renderPacketRows(lastTraceState);
    });
  });

  connectBtnEl?.addEventListener('click', async () => {
    const status = await GetStatus().catch(() => ({ connected: false }));
    if (status.connected || dbgIsUp) {
      try {
        await Disconnect();
        showToast(t('toast_session_stopped'));
      } catch (e) {
        showToast(t('toast_disconnect_error', cleanError(e)));
      }
      dbgConnecting = false;
      await pollDebugState();
      return;
    }

    if (dbgConnecting) return;

    const prof = await GetActiveProfile().catch(() => null);
    if (!prof || !prof.server) {
      openModal();
      showToast(t('toast_paste_first'));
      return;
    }

    hideErrorBanner();
    dismissedErrorMsg = '';
    dbgConnecting = true;
    connectBtnEl.classList.add('connecting');
    connectBtnEl.classList.remove('connected');
    if (connectTextEl) connectTextEl.textContent = t('dbg_connecting');
    if (connPillEl) {
      connPillEl.classList.add('connecting');
      connPillEl.classList.remove('connected');
    }
    if (connTextEl) connTextEl.textContent = t('dbg_handshake');

    try {
      await Connect(dbgMode);
      showToast(t('toast_connected_capture'));
    } catch (err) {
      const msg = cleanError(err) || t('status_failed');
      showErrorBanner(msg);
      showToast(msg, 4500);
    } finally {
      dbgConnecting = false;
      await pollDebugState();
    }
  });

  function renderPacketRows(trace) {
    if (!packetsBodyEl) return;
    const pkts = Array.isArray(trace?.recentPackets) ? trace.recentPackets : [];
    const filtered = pkts.filter((p) => matchesPacketFilter(p, dbgPacketFilter));
    if (filterCountEl) filterCountEl.textContent = `${filtered.length}/${trace?.capturedPackets || pkts.length}`;

    if (filtered.length === 0) {
      packetsBodyEl.innerHTML = `<tr><td colspan="8" class="dbg-empty-cell">${escapeHtml(t('dbg_empty_packets'))}</td></tr>`;
      return;
    }

    packetsBodyEl.innerHTML = filtered
      .map((p) => {
        const dirCls = p.dir === 'OUT' ? 'dbg-dir-out' : 'dbg-dir-in';
        const pCls = protoClassName(p.proto);
        return `<tr>
          <td>${Number(p.index) || 0}</td>
          <td>${Number(p.timeMs || 0).toFixed(2)}</td>
          <td><span class="dbg-dir-pill ${dirCls}">${escapeHtml(p.dir)}</span></td>
          <td>${escapeHtml(p.src)} → ${escapeHtml(p.dst)}</td>
          <td><span class="dbg-proto-pill ${pCls}">${escapeHtml(p.proto)}</span></td>
          <td>${escapeHtml(p.summary)}</td>
          <td>${Number(p.size) || 0} B</td>
          <td>${Number(p.entropy || 0).toFixed(2)}</td>
        </tr>`;
      })
      .join('');
  }

  function renderCoreLogs(logs) {
    if (!logsListEl) return;
    const arr = Array.isArray(logs) ? logs : [];
    const tail = arr.length > 0 ? arr[arr.length - 1] : null;
    const key = `${arr.length}:${tail ? tail.time + tail.line : ''}`;
    if (key === lastLogsKey) return;
    lastLogsKey = key;
    if (arr.length === 0) {
      logsListEl.innerHTML = `<div class="dbg-empty-sm">${escapeHtml(t('dbg_empty_logs'))}</div>`;
      return;
    }
    const atBottom = logsListEl.scrollHeight - logsListEl.scrollTop - logsListEl.clientHeight < 40;
    logsListEl.innerHTML = arr
      .map((l) => `<div class="dbg-log-line ${l.stream === 'stderr' ? 'stderr' : ''}">
        <span class="dbg-log-time">${escapeHtml(l.time)}</span>
        <span class="dbg-log-stream">${escapeHtml(l.stream)}</span>
        <span class="dbg-log-msg">${escapeHtml(l.line)}</span>
      </div>`)
      .join('');
    if (atBottom) logsListEl.scrollTop = logsListEl.scrollHeight;
  }

  async function pollDebugState() {
    if (isPollingDebug) return;
    isPollingDebug = true;
    try {
      const [state, status] = await Promise.all([
        GetDebugState(),
        GetStatus().catch(() => ({ connected: false }))
      ]);

      const meta = state?.meta || {};
      const trace = state?.trace || {};
      const saved = Array.isArray(state?.savedTraces) ? state.savedTraces : [];
      lastCoreLogs = Array.isArray(state?.coreLogs) ? state.coreLogs : [];
      lastTraceState = trace;

      if (coreBadgeEl && meta.coreBinaryPath) {
        coreBadgeEl.textContent = `core: ${meta.coreBinaryPath}`;
      }

      const isUp = !!status.connected;
      const isTrying = (!!status.connecting || dbgConnecting) && !isUp;
      const hasCore = !!status.coreConnected;
      dbgIsUp = isUp;

      document.querySelectorAll('.dbg-mode-tab').forEach((b) => {
        b.classList.toggle('disabled', isUp || isTrying);
      });

      if (isUp) {
        connPillEl?.classList.add('connected');
        connPillEl?.classList.remove('connecting');
        if (connTextEl) connTextEl.textContent = t('dbg_connected_mode', (status.mode || dbgMode).toUpperCase());

        connectBtnEl?.classList.add('connected');
        connectBtnEl?.classList.remove('connecting');
        if (connectTextEl) connectTextEl.textContent = t('dbg_connect_btn_active');
        hideErrorBanner();
      } else if (isTrying) {
        connPillEl?.classList.remove('connected');
        connPillEl?.classList.add('connecting');
        if (connTextEl) {
          connTextEl.textContent = hasCore ? t('dbg_webrtc_ok') : t('dbg_handshake');
        }

        connectBtnEl?.classList.remove('connected');
        connectBtnEl?.classList.add('connecting');
        if (connectTextEl) {
          connectTextEl.textContent = hasCore ? t('dbg_server_launching') : t('dbg_connecting');
        }
      } else {
        connPillEl?.classList.remove('connected', 'connecting');
        if (connTextEl) connTextEl.textContent = t('status_disconnected');

        connectBtnEl?.classList.remove('connected', 'connecting');
        if (connectTextEl) connectTextEl.textContent = t('dbg_connect_btn');

        if (status.lastError && status.lastError !== dismissedErrorMsg) {
          showErrorBanner(status.lastError);
        }
      }

      if (statDownEl) statDownEl.textContent = status.downSpeed || '0.0 KB/s';
      if (statUpEl) statUpEl.textContent = status.upSpeed || '0.0 KB/s';
      if (statTimeEl) statTimeEl.textContent = status.runtime || '00:00';

      if (tracePathEl) {
        const p = meta.activeTraceFile || trace.traceFile || '';
        tracePathEl.dataset.fullPath = p;
        tracePathEl.textContent = p ? p : t('dbg_waiting_session');
      }

      stageStun?.classList.toggle('ok', !!trace.sawStunBinding);
      stageCh?.classList.toggle('ok', !!trace.sawClientHello);
      stageHvr?.classList.toggle('ok', !!trace.sawHelloVerify);
      stageCert?.classList.toggle('ok', !!trace.sawCertRequest);
      stageSrtp?.classList.toggle('ok', !!trace.sawSrtpActive);

      if (kpiPackets) {
        const totalEver = Number(trace.totalPacketsEver || 0);
        const cap = Number(trace.capturedPackets || 0);
        kpiPackets.textContent = totalEver > cap ? `${cap} / ${totalEver}` : `${cap}`;
      }
      if (kpiBytes) kpiBytes.textContent = formatBytes(trace.totalBytes || 0);
      if (kpiMedia) kpiMedia.textContent = `${trace.opusCount || 0} / ${trace.vp8Count || 0} / ${trace.srtcpCount || 0}`;
      if (kpiEntropy) {
        kpiEntropy.textContent = trace.capturedPackets > 0
          ? `${Number(trace.meanMediaEntropy || 0).toFixed(3)} / ${Number(trace.aggregateEntropy || 0).toFixed(3)}`
          : '—';
      }
      if (kpiDuration) kpiDuration.textContent = `${Number(trace.durationMs || 0).toFixed(1)} ms`;

      if (savedCountEl) savedCountEl.textContent = String(saved.length);
      if (savedTracesEl) {
        if (saved.length === 0) {
          savedTracesEl.innerHTML = `<div class="dbg-empty-sm">${escapeHtml(t('dbg_no_dumps'))}</div>`;
        } else {
          savedTracesEl.innerHTML = saved
            .map((item) => {
              const active = meta.activeTraceFile && item.path === meta.activeTraceFile ? 'active' : '';
              return `<button class="dbg-trace-item ${active}" type="button" data-trace-path="${escapeHtml(item.path)}">
                <div class="dbg-trace-item-name">${escapeHtml(item.name)}</div>
                <div class="dbg-trace-item-meta"><span>${escapeHtml(formatBytes(item.sizeBytes))}</span><span>${escapeHtml(item.modTime)}</span></div>
              </button>`;
            })
            .join('');
          savedTracesEl.querySelectorAll('.dbg-trace-item').forEach((btn) => {
            btn.addEventListener('click', async () => {
              const p = btn.dataset.tracePath;
              if (!p) return;
              await SelectTraceFile(p);
              lastDumpKey = '';
              await pollDebugState();
              if (dbgActiveTab === 'dump') await refreshDumpPreview(true);
            });
          });
        }
      }

      renderPacketRows(trace);
      renderCoreLogs(lastCoreLogs);
      if (dbgActiveTab === 'dump') {
        await refreshDumpPreview(false);
      }
    } catch (_) {
    } finally {
      isPollingDebug = false;
    }
  }

  await updateNodeCard();
  await pollDebugState();
  setInterval(pollDebugState, 600);
}

// Language Toggles
const btnLangToggle = document.getElementById('btnLangToggle');
const btnHappLangToggle = document.getElementById('btnHappLangToggle');
const dbgBtnLangToggle = document.getElementById('dbgBtnLangToggle');

function handleLangCycle() {
  cycleLanguage();
  updateNodeCard();
  if (!isConnected && !isConnecting) {
    statusTitleText.textContent = t('status_disconnected');
    statusSub.textContent = t('status_ready');
  } else if (isConnected) {
    statusTitleText.textContent = t('status_protected');
  }
  if (btnRuleSubmit) {
    btnRuleSubmit.textContent = editingRuleId ? t('rule_update_btn') : t('rule_add_btn');
  }
  renderPresets();
  renderRoutingRules();
  renderHappApps();
}

if (btnLangToggle) btnLangToggle.addEventListener('click', handleLangCycle);
if (btnHappLangToggle) btnHappLangToggle.addEventListener('click', handleLangCycle);
if (dbgBtnLangToggle) dbgBtnLangToggle.addEventListener('click', handleLangCycle);

async function bootstrapApp() {
  let meta = null;
  try {
    meta = await GetAppMeta();
  } catch (_) {}

  if (meta && meta.debugMode) {
    await initDebugStudio(meta);
    return;
  }

  resizeSpeedCanvas();
  renderWave();
  updateNodeCard();
}

// Initialize i18n BEFORE bootstrapping UI
initI18n();
bootstrapApp();
