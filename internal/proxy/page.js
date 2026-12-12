function gozarCopy(text) {
  if (navigator.clipboard && window.isSecureContext) return navigator.clipboard.writeText(text);
  return new Promise(function (resolve, reject) {
    var t = document.createElement("textarea");
    t.value = text;
    t.setAttribute("readonly", "");
    t.style.position = "fixed";
    t.style.opacity = "0";
    document.body.appendChild(t);
    t.select();
    try { document.execCommand("copy") ? resolve() : reject(); } catch (e) { reject(e); } finally { document.body.removeChild(t); }
  });
}
document.addEventListener("click", function (e) {
  var b = e.target.closest("button[data-copy]");
  if (!b) return;
  var label = b.textContent;
  var show = function (text) { b.textContent = text; setTimeout(function () { b.textContent = label; }, 1400); };
  gozarCopy(b.getAttribute("data-copy")).then(function () { show("Copied"); }, function () { show("Select and copy"); });
});