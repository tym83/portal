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
