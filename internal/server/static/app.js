document.addEventListener("DOMContentLoaded", function () {
  var form = document.getElementById("refresh-form");
  if (form) {
    form.addEventListener("submit", function (event) {
      event.preventDefault();
      var button = form.querySelector("button");
      if (button) {
        button.disabled = true;
        button.textContent = "Refreshing…";
      }
      fetch(form.action, { method: "POST" }).finally(function () {
        setTimeout(function () {
          window.location.reload();
        }, 2000);
      });
    });
  }

  var asOf = document.getElementById("as-of");
  if (asOf) {
    var update = function () {
      var value = asOf.getAttribute("datetime");
      if (!value) {
        return;
      }
      var then = new Date(value).getTime();
      if (isNaN(then)) {
        return;
      }
      asOf.textContent = relativeTime(Math.round((Date.now() - then) / 1000));
    };
    update();
    setInterval(update, 30000);
  }
});

function relativeTime(seconds) {
  if (seconds < 60) {
    return "just now";
  }
  var minutes = Math.round(seconds / 60);
  if (minutes < 60) {
    return minutes + (minutes === 1 ? " minute ago" : " minutes ago");
  }
  var hours = Math.round(minutes / 60);
  if (hours < 24) {
    return hours + (hours === 1 ? " hour ago" : " hours ago");
  }
  var days = Math.round(hours / 24);
  return days + (days === 1 ? " day ago" : " days ago");
}
