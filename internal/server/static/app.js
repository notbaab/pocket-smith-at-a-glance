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

  var grid = document.getElementById("savings-grid");
  if (grid) {
    var dragging = null;

    grid.addEventListener("dragstart", function (event) {
      var card = event.target.closest(".account-card");
      if (!card) {
        return;
      }
      dragging = card;
      card.classList.add("dragging");
      event.dataTransfer.effectAllowed = "move";
    });

    grid.addEventListener("dragend", function () {
      if (dragging) {
        dragging.classList.remove("dragging");
        dragging = null;
        persistOrder(grid);
      }
    });

    grid.addEventListener("dragover", function (event) {
      if (!dragging) {
        return;
      }
      event.preventDefault();
      var target = closestCard(grid, dragging, event.clientX, event.clientY);
      if (!target) {
        grid.appendChild(dragging);
        return;
      }
      if (target.before) {
        grid.insertBefore(dragging, target.card);
      } else {
        grid.insertBefore(dragging, target.card.nextSibling);
      }
    });

    grid.addEventListener("drop", function (event) {
      event.preventDefault();
    });
  }
});

function closestCard(grid, dragging, x, y) {
  var cards = grid.querySelectorAll(".account-card:not(.dragging)");
  var closest = null;
  var closestDistance = Infinity;
  for (var i = 0; i < cards.length; i++) {
    var box = cards[i].getBoundingClientRect();
    var cx = box.left + box.width / 2;
    var cy = box.top + box.height / 2;
    var distance = Math.pow(x - cx, 2) + Math.pow(y - cy, 2);
    if (distance < closestDistance) {
      closestDistance = distance;
      closest = { card: cards[i], before: x < cx };
    }
  }
  return closest;
}

function persistOrder(grid) {
  var ids = [];
  var cards = grid.querySelectorAll(".account-card");
  for (var i = 0; i < cards.length; i++) {
    ids.push(cards[i].getAttribute("data-account-id"));
  }
  fetch("/accounts/reorder", {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: "order=" + encodeURIComponent(ids.join(",")),
  });
}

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
