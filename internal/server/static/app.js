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

  document.querySelectorAll(".history").forEach(setUpHistory);
  setUpExpansion();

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

function setUpHistory(figure) {
  var points = JSON.parse(figure.getAttribute("data-points"));
  var plot = figure.querySelector(".history-plot");
  var cursor = figure.querySelector(".history-cursor");
  var dot = figure.querySelector(".history-dot");
  var readout = figure.querySelector(".history-readout");
  var summary = Array.from(readout.childNodes);
  var last = points.length - 1;
  var selected = last;

  function moveDot(point) {
    dot.style.left = point.x + "%";
    dot.style.top = point.y + "%";
  }

  function select(index) {
    selected = Math.max(0, Math.min(last, index));
    var point = points[selected];
    moveDot(point);
    cursor.style.left = point.x + "%";
    cursor.hidden = false;

    var date = document.createElement("span");
    date.textContent = point.date;
    var balance = document.createElement("strong");
    balance.textContent = point.balance;
    readout.replaceChildren(date, balance);
  }

  function reset() {
    selected = last;
    moveDot(points[last]);
    cursor.hidden = true;
    readout.replaceChildren.apply(readout, summary);
  }

  function selectNearest(event) {
    var box = plot.getBoundingClientRect();
    var x = ((event.clientX - box.left) / box.width) * 100;
    var nearest = 0;
    for (var i = 1; i < points.length; i++) {
      if (Math.abs(points[i].x - x) < Math.abs(points[nearest].x - x)) {
        nearest = i;
      }
    }
    select(nearest);
  }

  plot.addEventListener("pointermove", selectNearest);
  plot.addEventListener("pointerdown", selectNearest);
  plot.addEventListener("pointerleave", reset);
  plot.addEventListener("focus", function () {
    select(selected);
  });
  plot.addEventListener("blur", reset);
  plot.addEventListener("keydown", function (event) {
    var targets = { ArrowLeft: selected - 1, ArrowRight: selected + 1, Home: 0, End: last };
    if (event.key in targets) {
      event.preventDefault();
      select(targets[event.key]);
    }
  });
}

function setUpExpansion() {
  var dialog = document.getElementById("expansion");
  if (!dialog) {
    return;
  }
  var shade = dialog.querySelector(".expansion-shade");
  var flipper = dialog.querySelector(".expansion-flipper");
  var reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
  var card = null;
  var animations = [];
  var closing = false;

  function animate(direction) {
    var small = card.getBoundingClientRect();
    var large = flipper.getBoundingClientRect();
    var scaleX = small.width / large.width;
    var scaleY = small.height / large.height;
    var moveX = small.left + small.width / 2 - (large.left + large.width / 2);
    var moveY = small.top + small.height / 2 - (large.top + large.height / 2);

    var front = flipper.querySelector(".account-card-front");
    front.style.width = small.width + "px";
    front.style.height = small.height + "px";
    front.style.transform =
      "translate(-50%, -50%) rotateY(180deg) scale(" + 1 / scaleX + ", " + 1 / scaleY + ")";

    var timing = {
      duration: reducedMotion.matches ? 0 : 700,
      easing: "cubic-bezier(0.45, 0, 0.15, 1)",
      direction: direction,
      fill: "both",
    };
    animations = [
      flipper.animate(
        {
          transform: [
            "translate(" + moveX + "px, " + moveY + "px) scale3d(" + scaleX + ", " + scaleY + ", " + scaleX + ") rotateY(-180deg)",
            "translate(0px, 0px) scale3d(1, 1, 1) rotateY(0deg)",
          ],
        },
        timing
      ),
      shade.animate({ opacity: [0, 1] }, timing),
    ];
  }

  function stopAnimations() {
    animations.forEach(function (animation) {
      animation.cancel();
    });
    animations = [];
  }

  function expand(from, html) {
    card = from;
    var front = card.querySelector(".account-card-front").cloneNode(true);
    front.inert = true;
    flipper.innerHTML = html;
    flipper.prepend(front);
    dialog.showModal();
    setUpHistory(flipper.querySelector(".expanded-card .history"));
    animate("normal");
    card.classList.add("expanded");
    animations[0].finished.then(function () {
      if (!closing) {
        stopAnimations();
      }
    }, function () {});
  }

  function collapse() {
    if (!card || closing) {
      return;
    }
    closing = true;
    if (animations.length > 0) {
      animations.forEach(function (animation) {
        animation.reverse();
      });
    } else {
      animate("reverse");
    }
    animations[0].finished.then(finish, function () {});
  }

  function finish() {
    if (!card) {
      return;
    }
    card.classList.remove("expanded");
    card = null;
    closing = false;
    dialog.close();
    stopAnimations();
    flipper.replaceChildren();
  }

  document.querySelectorAll(".expand-button").forEach(function (button) {
    button.addEventListener("click", function () {
      var from = button.closest(".account-card");
      fetch("/accounts/" + from.getAttribute("data-account-id") + "/history")
        .then(function (response) {
          if (!response.ok) {
            throw new Error("history request failed: " + response.status);
          }
          return response.text();
        })
        .then(function (html) {
          if (!card) {
            expand(from, html);
          }
        });
    });
  });

  dialog.addEventListener("click", function (event) {
    if (event.target.closest(".collapse-button") || !event.target.closest(".expanded-card")) {
      collapse();
    }
  });
  dialog.addEventListener("cancel", function (event) {
    event.preventDefault();
    collapse();
  });
  dialog.addEventListener("close", finish);
}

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
