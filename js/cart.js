const form = document.getElementById('cart-form');
if (form) {
  const inputs = [...form.querySelectorAll('input[data-price]')];
  const status = document.querySelector('[data-cart-status]');
  const money = new Intl.NumberFormat('ru-RU', {
    style: 'currency', currency: 'RUB', maximumFractionDigits: 0,
  });
  const unsaved = new Map();
  let pending = null;

  // Только один запрос одновременно: медленный ответ не затрёт новое количество.
  async function save() {
    while (unsaved.size) {
      const batch = new Map(unsaved);
      const response = await fetch(form.action, {
        method: 'POST', body: new URLSearchParams(batch),
        headers: { Accept: 'application/json' }, keepalive: true,
      });
      if (!response.ok) throw new Error('Ошибка сохранения');
      for (const [key, value] of batch) {
        if (unsaved.get(key) === value) unsaved.delete(key);
      }
    }
  }

  function changed(input) {
    if (!input.validity.valid) {
      status.textContent = 'Введите целое количество от 0 до 99.';
      return;
    }
    let total = 0;
    for (const field of inputs) {
      const amount = Number(field.dataset.price) * Number(field.value);
      field.closest('[data-cart-line]').querySelector('[data-subtotal]').textContent = money.format(amount);
      total += amount;
    }
    document.querySelector('[data-total]').textContent = money.format(total);
    unsaved.set(input.name, input.value);
    status.textContent = 'Сохраняем…';
    if (!pending) {
      pending = save()
        .then(() => { status.textContent = 'Сохранено'; })
        .catch(() => { status.textContent = 'Не удалось сохранить. Нажмите «Пересчитать».'; })
        .finally(() => { pending = null; });
    }
  }

  form.addEventListener('input', (event) => {
    if (inputs.includes(event.target)) changed(event.target);
  });
  form.addEventListener('click', (event) => {
    const button = event.target.closest('[data-step]');
    if (!button) return;
    const input = button.closest('[data-cart-line]').querySelector('input[data-price]');
    input.stepUp(Number(button.dataset.step));
    changed(input);
  });
  form.addEventListener('submit', async (event) => {
    if (!pending) return;
    event.preventDefault();
    const button = event.submitter;
    await pending;
    form.requestSubmit(button);
  });
}
