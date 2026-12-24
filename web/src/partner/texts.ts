import type { Lang } from "../shared/boot.ts";
import type { HomeTexts } from "../shared/texts.ts";

export const partnerTexts: Record<Lang, HomeTexts> = {
  en: {
    lead: (company) =>
      `This portal is for the partners of ${company === "" ? "our company" : company}. It keeps the price lists and sales materials, and it is the place to register your deals.`,
    inside: [
      { title: "Price lists and materials", text: "Current prices and files you can show to your customer." },
      { title: "Deal registration", text: "You tell us about your deal, we review it and answer until what day it is reserved for you." },
    ],
  },
  ru: {
    lead: (company) =>
      `Этот портал открыт для партнёров ${company === "" ? "нашей компании" : `компании ${company}`}. Здесь лежат прайс-листы и материалы для продаж, и здесь же вы регистрируете свои сделки.`,
    inside: [
      { title: "Прайс-листы и материалы", text: "Действующие цены и файлы, которые можно показать вашему заказчику." },
      { title: "Регистрация сделок", text: "Вы сообщаете о своей сделке, мы рассматриваем её и отвечаем, до какого дня она закреплена за вами." },
    ],
  },
};
