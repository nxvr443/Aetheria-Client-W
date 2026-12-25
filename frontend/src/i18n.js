import en from './locales/en.json';
import ru from './locales/ru.json';
import zh from './locales/zh.json';

const dictionaries = { en, ru, zh };

let currentLang = 'en';
const listeners = [];

export function initI18n() {
  const saved = localStorage.getItem('aetheria_lang');
  if (saved && dictionaries[saved]) {
    currentLang = saved;
  } else {
    // Detect system language
    const sys = (navigator.language || navigator.userLanguage || '').toLowerCase();
    if (sys.startsWith('ru') || sys.startsWith('be') || sys.startsWith('uk') || sys.startsWith('kk')) {
      currentLang = 'ru';
    } else if (sys.startsWith('zh')) {
      currentLang = 'zh';
    } else {
      currentLang = 'en';
    }
  }
  applyTranslations();
  return currentLang;
}

export function getLanguage() {
  return currentLang;
}

export function setLanguage(lang) {
  if (!dictionaries[lang]) return;
  currentLang = lang;
  localStorage.setItem('aetheria_lang', lang);
  applyTranslations();
  listeners.forEach(fn => {
    try { fn(currentLang); } catch (_) {}
  });
}

export function cycleLanguage() {
  const order = ['en', 'ru', 'zh'];
  const nextIdx = (order.indexOf(currentLang) + 1) % order.length;
  setLanguage(order[nextIdx]);
  return order[nextIdx];
}

export function onLanguageChange(fn) {
  listeners.push(fn);
}

export function t(key, ...args) {
  const dict = dictionaries[currentLang] || dictionaries.en;
  let str = dict[key] || (dictionaries.en && dictionaries.en[key]) || key;
  if (args.length > 0) {
    args.forEach(arg => {
      str = str.replace(/%s|%d/, String(arg));
    });
  }
  return str;
}

export function applyTranslations() {
  document.querySelectorAll('[data-i18n]').forEach(el => {
    const key = el.getAttribute('data-i18n');
    if (key) {
      el.textContent = t(key);
    }
  });

  document.querySelectorAll('[data-i18n-html]').forEach(el => {
    const key = el.getAttribute('data-i18n-html');
    if (key) {
      el.innerHTML = t(key);
    }
  });

  document.querySelectorAll('[data-i18n-title]').forEach(el => {
    const key = el.getAttribute('data-i18n-title');
    if (key) {
      el.setAttribute('title', t(key));
    }
  });

  document.querySelectorAll('[data-i18n-ph]').forEach(el => {
    const key = el.getAttribute('data-i18n-ph');
    if (key) {
      el.setAttribute('placeholder', t(key));
    }
  });

  const langLabel = currentLang.toUpperCase();
  ['lblLang', 'lblHappLang', 'dbgLblLang'].forEach(id => {
    const el = document.getElementById(id);
    if (el) el.textContent = langLabel;
  });
}
