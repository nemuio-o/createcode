(function () {
  "use strict";
  var params = new URLSearchParams(window.location.search);
  var token = params.get("pair");
  if (!token) {
    return;
  }
  history.replaceState(null, "", "/");
  fetch("/desktop-api/pair", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ token: token })
  }).then(function (response) {
    if (response.status === 204) {
      window.location.replace("/");
      return;
    }
    throw new Error("pairing rejected");
  }).catch(function () {
    var status = document.getElementById("pair-status");
    if (status) {
      status.textContent = "This pairing link is invalid or has expired. / このペアリングリンクは無効か、期限切れです。";
    }
  });
})();
