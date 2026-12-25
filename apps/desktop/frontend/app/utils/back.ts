// The phone's Back button closes what is open on top before it leaves the
// page or the app. Returns whether there was something to close.
export function goBack(doc: Document = document): boolean {
  const tour = doc.querySelector<HTMLElement>(".driver-popover-close-btn");
  if (tour) return (tour.click(), true);
  const dialog = [...doc.querySelectorAll("dialog[open]")].pop();
  if (dialog) return (dialog.dispatchEvent(new Event("cancel", { cancelable: true })), true); // as Escape does
  const popover = [...doc.querySelectorAll<HTMLElement>("[popover]")].filter((p) => p.matches(":popover-open")).pop();
  if (popover) return (popover.hidePopover(), true);
  const leave = doc.querySelector<HTMLElement>("[data-back]"); // a page that is left as a whole
  if (leave) return (leave.click(), true);
  return false;
}
