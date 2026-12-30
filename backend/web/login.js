'use strict';

const form = document.querySelector('#login');
const message = document.querySelector('#message');
form.addEventListener('submit', async event => {
  event.preventDefault();
  const button = form.querySelector('button');
  button.disabled = true;
  message.textContent = '';
  try {
    const result = await fetch('/api/login', {
      method: 'POST', headers: {'Content-Type': 'application/json'},
      body: JSON.stringify(Object.fromEntries(new FormData(form)))
    });
    if (!result.ok) throw new Error((await result.json()).error);
    location.replace('/');
  } catch (error) {
    message.textContent = error.message;
  } finally {
    button.disabled = false;
  }
});
