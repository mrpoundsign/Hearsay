(() => {
  const subnav = document.querySelector('.sidebar-subnav');
  if (!subnav) return;

  const navLinks = Array.from(subnav.querySelectorAll('a[href^="#"]'));
  if (navLinks.length === 0) return;

  if (typeof CSS !== 'undefined' && CSS.supports && CSS.supports('scroll-target-group: auto')) {
    const syncAriaCurrent = () => {
      const currentLink = subnav.querySelector('a:target-current');
      navLinks.forEach((link) => {
        if (link === currentLink) {
          link.setAttribute('aria-current', 'true');
        } else {
          link.removeAttribute('aria-current');
        }
      });
    };
    syncAriaCurrent();
    document.addEventListener('scrollend', syncAriaCurrent, { passive: true });
    return;
  }

  const sections = navLinks
    .map((link) => {
      const id = link.getAttribute('href').slice(1);
      return document.getElementById(id);
    })
    .filter(Boolean);

  if (sections.length === 0 || typeof IntersectionObserver === 'undefined') return;

  const setActiveId = (activeId) => {
    navLinks.forEach((link) => {
      const isActive = link.getAttribute('href') === `#${activeId}`;
      link.classList.toggle('target-current', isActive);
      if (isActive) {
        link.setAttribute('aria-current', 'true');
      } else {
        link.removeAttribute('aria-current');
      }
    });
  };

  const observer = new IntersectionObserver(
    (entries) => {
      entries.forEach((entry) => {
        if (entry.isIntersecting) {
          setActiveId(entry.target.id);
        }
      });
    },
    { rootMargin: '-20% 0px -65% 0px', threshold: 0 }
  );

  sections.forEach((section) => observer.observe(section));
})();

(() => {
  if (typeof HTMLDialogElement === 'undefined') return;
  const figures = Array.from(document.querySelectorAll('.media-card'));
  if (figures.length === 0) return;

  const lightbox = document.createElement('dialog');
  lightbox.className = 'media-lightbox';
  lightbox.setAttribute('closedby', 'any');
  lightbox.setAttribute('aria-labelledby', 'media-lightbox-caption');

  const header = document.createElement('div');
  header.className = 'media-lightbox-header';

  const captionEl = document.createElement('p');
  captionEl.id = 'media-lightbox-caption';
  captionEl.className = 'media-lightbox-caption';

  const closeForm = document.createElement('form');
  closeForm.method = 'dialog';

  const closeBtn = document.createElement('button');
  closeBtn.type = 'submit';
  closeBtn.className = 'media-lightbox-close';
  closeBtn.autofocus = true;
  closeBtn.setAttribute('aria-label', 'Close enlarged screenshot');
  closeBtn.textContent = 'Close';
  closeForm.appendChild(closeBtn);

  header.append(captionEl, closeForm);

  const body = document.createElement('div');
  body.className = 'media-lightbox-body';

  const enlargedImg = document.createElement('img');
  enlargedImg.className = 'media-lightbox-img';
  enlargedImg.alt = '';
  body.appendChild(enlargedImg);

  lightbox.append(header, body);
  document.body.appendChild(lightbox);

  lightbox.addEventListener('close', () => {
    lightbox.returnValue = '';
  });

  if (!('closedBy' in HTMLDialogElement.prototype)) {
    const isOutside = (e) => {
      const r = lightbox.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    let pressedOutside = false;
    lightbox.addEventListener('pointerdown', (e) => {
      pressedOutside = isOutside(e);
    });
    lightbox.addEventListener('pointerup', (e) => {
      if (pressedOutside && isOutside(e)) {
        lightbox.close();
      }
    });
  }

  figures.forEach((figure) => {
    const img = figure.querySelector('img');
    if (!img) return;
    const caption = figure.querySelector('figcaption');
    const captionText = caption ? caption.textContent.trim() : img.alt || 'Screenshot';

    const trigger = document.createElement('button');
    trigger.type = 'button';
    trigger.className = 'media-trigger';
    trigger.setAttribute('aria-label', `Enlarge screenshot: ${captionText}`);

    img.parentNode.insertBefore(trigger, img);
    trigger.appendChild(img);

    if (caption) {
      const hint = document.createElement('span');
      hint.className = 'media-hint';
      hint.setAttribute('aria-hidden', 'true');
      hint.textContent = 'Click to enlarge';
      caption.appendChild(hint);
    }

    trigger.addEventListener('click', () => {
      enlargedImg.src = img.currentSrc || img.src;
      enlargedImg.alt = img.alt;
      if (img.naturalWidth > 0 && img.naturalHeight > 0) {
        enlargedImg.width = img.naturalWidth;
        enlargedImg.height = img.naturalHeight;
      } else {
        enlargedImg.removeAttribute('width');
        enlargedImg.removeAttribute('height');
      }
      captionEl.textContent = captionText;
      lightbox.showModal();
    });
  });
})();
