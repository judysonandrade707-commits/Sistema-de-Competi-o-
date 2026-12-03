(() => {
  'use strict';

  const navToggle = document.querySelector('.nav-toggle');
  const navigation = document.querySelector('.main-nav');
  if (navToggle && navigation) {
    navToggle.addEventListener('click', () => {
      const open = navigation.classList.toggle('is-open');
      navToggle.setAttribute('aria-expanded', String(open));
    });
    navigation.querySelectorAll('a').forEach((link) => link.addEventListener('click', () => {
      navigation.classList.remove('is-open');
      navToggle.setAttribute('aria-expanded', 'false');
    }));
  }

  document.querySelectorAll('.flash-close').forEach((button) => {
    button.addEventListener('click', () => button.closest('.flash')?.classList.add('is-hidden'));
  });

  document.querySelectorAll('.file-input').forEach((input) => {
    input.addEventListener('change', () => {
      const label = input.closest('.file-control')?.querySelector('.file-label');
      if (label) label.textContent = input.files?.[0]?.name || 'Selecionar imagem';
    });
  });

  document.querySelectorAll('.delete-form').forEach((form) => {
    form.addEventListener('submit', (event) => {
      if (!window.confirm(form.dataset.confirm || 'Deseja realmente excluir este item?')) event.preventDefault();
    });
  });

  document.querySelectorAll('[data-auto-submit]').forEach((select) => {
    select.addEventListener('change', () => select.form?.submit());
  });

  document.querySelectorAll('[data-filter]').forEach((button) => {
    button.addEventListener('click', () => {
      const filter = button.dataset.filter;
      document.querySelectorAll('[data-filter]').forEach((item) => item.classList.toggle('is-active', item === button));
      document.querySelectorAll('[data-guest-status]').forEach((guest) => {
        guest.hidden = filter !== 'todos' && guest.dataset.guestStatus !== filter;
      });
    });
  });

  const eventCard = document.querySelector('[data-event-date]');
  if (eventCard) {
    const dateValue = eventCard.dataset.eventDate;
    const countdown = eventCard.querySelector('.countdown');
    const empty = eventCard.querySelector('.countdown-empty');
    const setValue = (key, value) => {
      const element = eventCard.querySelector(`[data-count="${key}"]`);
      if (element) element.textContent = String(value).padStart(2, '0');
    };
    const updateCountdown = () => {
      if (!dateValue) {
        countdown.hidden = true;
        empty.hidden = false;
        return;
      }
      const target = new Date(dateValue);
      const remaining = target.getTime() - Date.now();
      if (Number.isNaN(target.getTime())) {
        countdown.hidden = true;
        empty.hidden = false;
        return;
      }
      countdown.hidden = false;
      empty.hidden = true;
      if (remaining <= 0) {
        setValue('days', 0); setValue('hours', 0); setValue('minutes', 0);
        empty.textContent = 'Hoje é dia de celebrar!';
        empty.hidden = false;
        return;
      }
      setValue('days', Math.floor(remaining / 86400000));
      setValue('hours', Math.floor((remaining % 86400000) / 3600000));
      setValue('minutes', Math.floor((remaining % 3600000) / 60000));
    };
    updateCountdown();
    window.setInterval(updateCountdown, 60000);
  }

  document.querySelectorAll('.progress-ring').forEach((ring) => {
    const value = Math.max(0, Math.min(100, Number(ring.dataset.progress || 0)));
    ring.style.setProperty('--progress', `${value * 3.6}deg`);
  });
})();
