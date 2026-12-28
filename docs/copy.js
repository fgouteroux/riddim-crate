// The buttons that copy a block of commands. They stay hidden without a clipboard.
if (navigator.clipboard) {
  for (const button of document.querySelectorAll('.copy')) {
    const label = button.textContent;
    button.hidden = false;
    button.onclick = async () => {
      try {
        await navigator.clipboard.writeText(button.previousElementSibling.textContent);
      } catch {
        getSelection().selectAllChildren(button.previousElementSibling);
        return;
      }
      button.textContent = button.dataset.done;
      setTimeout(() => { button.textContent = label; }, 2000);
    };
  }
}
