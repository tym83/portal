# A guest's access

The browser scenarios in `e2e/` follow this text. Each runs on a stand with a real CRM and a mail catcher, at the width of a computer and of a phone.

1. **An invited person signs in.** An employee invites a person on the Portal tab of the company. The person gets one letter with the plain address of the portal, asks for a code, enters it and sees the screen "Now" with the name of their organization and the employee who answers for it. After the first sign-in the CRM shows the access as active.
2. **A wrong code.** The person enters a wrong code, reads what to do and enters the right one. The whole way is passed with the keyboard alone.
3. **An expired code.** Ten minutes after the request the right code no longer works, and the page offers a new one.
4. **A person who was not invited.** Every answer and every word on the page is the one an invited person sees. No letter goes out.
5. **Closing with an open page.** The employee closes the access. The next request of the open page is refused, and the page says that the session has ended. The CRM says "closed" only after the portal confirmed it.
6. **A person leaves.** An employee notes in the CRM that the person left the company. The access closes by itself.
7. **Strangers use up the codes.** Somebody asks for codes to the guest's address again and again. The guest cannot get another code for a while, reads that the code they have still works, enters it and is in.
8. **A strange name.** The name on the guest's card has a line break and hundreds of letters. The guest signs in, and the CRM says that everything was delivered.
9. **The portal is out of date.** The CRM is stopped. After fifteen minutes an open page says that the portal is not available, and so does the first page. When the CRM works again, the open page comes back by itself.
