package letters

// russian is the language with texts of its own; everything else is in
// English.
const russian = "ru"

// codeText is the letter with a code. The code is in two groups, which are
// easier to read over to another screen.
func codeText(lang, code, portal, origin string) text {
	shown := code[:len(code)/2] + " " + code[len(code)/2:]
	if lang == russian {
		return text{subject: "Код для входа: " + portal, big: 1, paragraphs: []string{
			"Ваш код для входа:",
			shown,
			"Введите его в том же браузере, где вы его запросили. Код действует 10 минут и подходит один раз.",
			"Никому не сообщайте этот код: мы никогда не просим его назвать или переслать. Если вы не запрашивали код, ничего делать не нужно, без него войти нельзя.",
			portal + ": " + origin,
		}}
	}
	return text{subject: "Your sign-in code: " + portal, big: 1, paragraphs: []string{
		"Your sign-in code is",
		shown,
		"Enter it in the browser where you asked for it. The code works once and for 10 minutes.",
		"Do not share this code with anyone. We never ask you to tell or forward it. If you did not ask for a code, you do not need to do anything: nobody can sign in without it.",
		portal + ": " + origin,
	}}
}

type invitation struct {
	portal, company, contact, email, origin string
}

// invitationText is the letter with an invitation. It names nobody but our
// own employee and company: the guest's name and organization may have come
// from a form that anybody can fill in.
func invitationText(lang string, x invitation) text {
	if lang == russian {
		who := "Вас приглашают"
		switch {
		case x.contact != "" && x.company != "":
			who = "Приглашение отправил сотрудник компании " + x.company + ": " + x.contact + ". Вас приглашают"
		case x.contact != "":
			who = "Приглашение отправил сотрудник " + x.contact + ". Вас приглашают"
		case x.company != "":
			who = "Компания " + x.company + " приглашает вас"
		}
		return text{subject: "Приглашение: " + x.portal, big: -1, paragraphs: []string{
			"Здравствуйте!",
			who + " в «" + x.portal + "».",
			"Откройте " + x.origin + " и войдите с адресом " + x.email + ". Пароль не нужен: на этот адрес придёт код для входа.",
			"Если у вас есть вопросы, ответьте на это письмо.",
		}}
	}
	who := "You are invited"
	switch {
	case x.contact != "" && x.company != "":
		who = x.contact + " from " + x.company + " invites you"
	case x.contact != "":
		who = x.contact + " invites you"
	case x.company != "":
		who = x.company + " invites you"
	}
	return text{subject: "Invitation: " + x.portal, big: -1, paragraphs: []string{
		"Hello,",
		who + " to " + x.portal + ".",
		"Open " + x.origin + " and sign in with the address " + x.email + ". You do not need a password: a sign-in code comes to this address.",
		"If you have a question, reply to this letter.",
	}}
}
