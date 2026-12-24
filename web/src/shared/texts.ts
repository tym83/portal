import type { Lang } from "./boot.ts";

/** What the first page of a face says. */
export interface HomeTexts {
  /** Who the portal is for and what it is about; company may be "". */
  lead: (company: string) => string;
  inside: { title: string; text: string }[];
}

interface CommonTexts {
  otherLanguage: string;
  accessTitle: string;
  access: string[];
  insideTitle: string;
  notFoundTitle: string;
  notFound: string;
  toHome: string;
}

export const common: Record<Lang, CommonTexts> = {
  en: {
    otherLanguage: "Русский",
    accessTitle: "How to get access",
    access: [
      "Access is by invitation. Write to the person you work with here, and they will send the invitation to your work address.",
      "The message says which address to sign in with. You will not need a password.",
    ],
    insideTitle: "What you will find inside",
    notFoundTitle: "Page not found",
    notFound: "Check the address, or open the link from the message again. If the page was here before, it may have been withdrawn.",
    toHome: "Go to the first page",
  },
  ru: {
    otherLanguage: "English",
    accessTitle: "Как получить доступ",
    access: [
      "Доступ открывается по приглашению. Напишите сотруднику, который с вами работает, и он отправит приглашение на ваш рабочий адрес почты.",
      "В письме сказано, с каким адресом входить. Пароль не понадобится.",
    ],
    insideTitle: "Что вы найдёте внутри",
    notFoundTitle: "Страница не найдена",
    notFound: "Проверьте адрес или откройте ссылку из письма ещё раз. Если раньше страница была здесь, доступ к ней могли закрыть.",
    toHome: "Перейти на первую страницу",
  },
};

export interface SignInTexts {
  title: string;
  email: string;
  emailHint: string;
  ask: string;
  asking: string;
  codeTitle: string;
  sent: (email: string) => string;
  sentAgain: string;
  code: string;
  enter: string;
  entering: string;
  askAgain: string;
  otherAddress: string;
  badAddress: string;
  badCode: string;
  wrongCode: string;
  noCode: string;
  tooOften: (minutes: number) => string;
  /** After a request for a code: one that came before still works. */
  tooManyCodes: (minutes: number) => string;
  haveCode: string;
  unavailable: string;
  offline: string;
}

/** minutesRu declines "minute" after a number for "через … минут". */
function minutesRu(n: number): string {
  const tens = n % 100;
  const ones = n % 10;
  if (ones === 1 && tens !== 11) {
    return `${String(n)} минуту`;
  }
  return ones >= 2 && ones <= 4 && (tens < 12 || tens > 14) ? `${String(n)} минуты` : `${String(n)} минут`;
}

export const signInTexts: Record<Lang, SignInTexts> = {
  en: {
    title: "Sign in",
    email: "Your work email",
    emailHint: "Use the address the invitation came to.",
    ask: "Get a code",
    asking: "Sending…",
    codeTitle: "Enter the code",
    sent: (email) =>
      `If ${email} was invited, a letter with a code is on its way there. It usually comes within a minute; look in the spam folder too. The code works for 10 minutes in this browser only.`,
    sentAgain: "A new code is on its way. The previous one no longer works.",
    code: "Code from the letter",
    enter: "Sign in",
    entering: "Checking…",
    askAgain: "Send a new code",
    otherAddress: "Use another address",
    badAddress: "This does not look like an email address. Check it and try again.",
    badCode: "The code has eight digits. Copy it from the letter once more.",
    wrongCode: "The code is wrong. Check it against the latest letter.",
    noCode: "This code does not work any more. Send a new one.",
    tooOften: (n) => `Too many tries. Try again in ${String(n)} ${n === 1 ? "minute" : "minutes"}.`,
    tooManyCodes: (n) => `No new code was sent: there were too many requests. A code you already have works for 10 minutes after it was sent. You can ask for a new one in ${String(n)} ${n === 1 ? "minute" : "minutes"}.`,
    haveCode: "I already have a code",
    unavailable: "The portal is not available right now. Try again in a few minutes.",
    offline: "The portal did not answer. Check your connection and try again.",
  },
  ru: {
    title: "Вход",
    email: "Рабочая почта",
    emailHint: "Введите адрес, на который пришло приглашение.",
    ask: "Получить код",
    asking: "Отправляем…",
    codeTitle: "Введите код",
    sent: (email) =>
      `Если адрес ${email} приглашён, на него придёт письмо с кодом. Обычно оно приходит в течение минуты; проверьте и папку со спамом. Код действует 10 минут и только в этом браузере.`,
    sentAgain: "Новый код отправлен. Предыдущий больше не действует.",
    code: "Код из письма",
    enter: "Войти",
    entering: "Проверяем…",
    askAgain: "Отправить новый код",
    otherAddress: "Указать другой адрес",
    badAddress: "Это не похоже на адрес почты. Проверьте его и попробуйте снова.",
    badCode: "В коде восемь цифр. Скопируйте его из письма ещё раз.",
    wrongCode: "Код не подошёл. Сверьте его с последним письмом.",
    noCode: "Этот код больше не действует. Отправьте новый.",
    tooOften: (n) => `Слишком много попыток. Попробуйте снова через ${minutesRu(n)}.`,
    tooManyCodes: (n) => `Новый код не отправлен: запросов было слишком много. Код, который у вас уже есть, действует 10 минут с момента отправки. Новый можно запросить через ${minutesRu(n)}.`,
    haveCode: "У меня уже есть код",
    unavailable: "Портал сейчас недоступен. Попробуйте снова через несколько минут.",
    offline: "Портал не ответил. Проверьте соединение и попробуйте снова.",
  },
};

interface NowTexts {
  title: string;
  loading: string;
  neededTitle: string;
  needed: string;
  newTitle: string;
  news: string;
  contactTitle: string;
  contact: string;
  noContact: string;
  othersTitle: string;
  offlineTitle: string;
  offline: string;
  again: string;
}

export const nowTexts: Record<Lang, NowTexts> = {
  en: {
    title: "Now",
    loading: "Opening…",
    neededTitle: "Needed from you",
    needed: "Nothing right now. If we need something from you, you will see it here.",
    newTitle: "What is new",
    news: "Nothing yet. What we prepare for you will appear here.",
    contactTitle: "Your contact",
    contact: "Write to this address with any question.",
    noContact: "We are choosing who will work with you. The name will appear here.",
    othersTitle: "Your other organizations",
    offlineTitle: "The portal did not answer",
    offline: "Check your connection and try again.",
    again: "Try again",
  },
  ru: {
    title: "Сейчас",
    loading: "Открываем…",
    neededTitle: "Что нужно от вас",
    needed: "Сейчас ничего. Если нам что-то от вас понадобится, вы увидите это здесь.",
    newTitle: "Что нового",
    news: "Пока ничего. Здесь появится то, что мы для вас подготовим.",
    contactTitle: "Кто с вами работает",
    contact: "По любому вопросу пишите на этот адрес.",
    noContact: "Мы выбираем сотрудника, который будет с вами работать. Его имя появится здесь.",
    othersTitle: "Другие ваши организации",
    offlineTitle: "Портал не ответил",
    offline: "Проверьте соединение и попробуйте снова.",
    again: "Попробовать снова",
  },
};

interface GuestTexts {
  signOut: string;
  chooseTitle: string;
  choose: string;
  endedTitle: string;
  ended: string;
  unavailableTitle: string;
  unavailable: string;
}

export const guestTexts: Record<Lang, GuestTexts> = {
  en: {
    signOut: "Sign out",
    chooseTitle: "Your organizations",
    choose: "You were invited by more than one organization. Which one do you want to open?",
    endedTitle: "You are signed out",
    ended: "Your session has ended, or your access was closed. Sign in again, and if the code does not come, write to the person you work with here.",
    unavailableTitle: "The portal is not available right now",
    unavailable: "This page opens by itself as soon as the portal works again. If you need something urgently, write to the person you work with here.",
  },
  ru: {
    signOut: "Выйти",
    chooseTitle: "Ваши организации",
    choose: "Вас пригласили несколько организаций. Какую открыть?",
    endedTitle: "Вы вышли из портала",
    ended: "Сеанс закончился или ваш доступ закрыли. Войдите снова, а если код не придёт, напишите сотруднику, который с вами работает.",
    unavailableTitle: "Портал сейчас недоступен",
    unavailable: "Страница откроется сама, как только портал снова заработает. Если дело срочное, напишите сотруднику, который с вами работает.",
  },
};
