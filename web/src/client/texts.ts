import type { Lang } from "../shared/boot.ts";
import type { HomeTexts } from "../shared/texts.ts";

export const clientTexts: Record<Lang, HomeTexts> = {
  en: {
    lead: (company) =>
      `This portal is for the clients of ${company === "" ? "our company" : company}. It keeps the documents we have prepared for you, and it is the place to ask us a question.`,
    inside: [
      { title: "Documents", text: "Proposals, contracts and plans. You always see the current version and can download it to a phone or a computer." },
      { title: "Questions", text: "You write a question and attach a file if you need to. The answer appears here, and we let you know by email." },
    ],
  },
  ru: {
    lead: (company) =>
      `Этот портал открыт для клиентов ${company === "" ? "нашей компании" : `компании ${company}`}. Здесь лежат документы, которые мы для вас подготовили, и здесь же вы можете задать нам вопрос.`,
    inside: [
      { title: "Документы", text: "Предложения, договоры и планы. Вы всегда видите действующую версию и можете скачать её на телефон или компьютер." },
      { title: "Вопросы", text: "Вы пишете вопрос и при необходимости прикладываете файл. Ответ появляется здесь, а о нём мы сообщаем письмом." },
    ],
  },
};
