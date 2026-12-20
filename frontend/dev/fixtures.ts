import type { Question } from '../src/api';
// Original synthetic layout fixtures. No official exam-bank text or illustrations.
const image = (name: string, alt: string) => ({ id: name, url: `/api/v1/dev-images/${name}.svg`, alt });
const fixtures = [
    { prompt: 'Перед початком поїздки ви помітили, що дзеркало змістилося. Що варто зробити?', options: ['Налаштувати дзеркало до початку руху.', 'Налаштовувати дзеркало під час розгону.', 'Продовжити поїздку без перевірки.'], images: [] },
    { prompt: 'На схемі показано автомобіль перед пішохідним переходом. Яка дія допоможе завчасно оцінити обстановку?', options: ['Збільшити швидкість перед переходом.', 'Зменшити швидкість і перевірити, чи немає пішоходів.', 'Дивитися лише на автомобіль попереду.'], images: [image('wide', 'Умовна схема: синій автомобіль наближається до пішохідного переходу.')] },
    { prompt: 'Ви плануєте поворот на вузьку вулицю. Попереду припаркований автомобіль обмежує огляд, а біля краю тротуару стоїть людина. Як підготуватися до маневру, щоб мати час зреагувати на можливу зміну обстановки?', options: ['Завчасно зменшити швидкість, перевірити дзеркала, позначити намір і переконатися, що маневр буде безпечним для всіх учасників руху.', 'Одразу почати поворот, орієнтуючись тільки на вільне місце перед автомобілем.', 'Прискоритися, щоб швидше минути ділянку з обмеженим оглядом.'], images: [image('tall', 'Умовна вертикальна схема вузької вулиці з припаркованим автомобілем.')] },
    { prompt: 'Порівняйте дві умовні ситуації. У якій водій залишив більше простору для безпечної зупинки?', options: ['У ситуації А — з більшою дистанцією.', 'У ситуації Б — з меншою дистанцією.', 'Дистанція не має значення.'], images: [image('pair-a', 'Ситуація А: два автомобілі з більшою дистанцією.'), image('pair-b', 'Ситуація Б: два автомобілі з меншою дистанцією.')] },
    { prompt: 'Під час дощу видимість погіршилася. Як варто обрати швидкість руху?', options: ['Зберігати її за будь-яких умов.', 'Збільшити, щоб скоротити час у дорозі.', 'Зменшити відповідно до видимості та стану дороги.'], images: [] },
];
const solutions = [1, 2, 1, 1, 3];
export const correctPosition = (position: number) => solutions[(position - 1) % fixtures.length];
export function questions(): Question[] {
    return Array.from({ length: 20 }, (_, i) => {
        const f = fixtures[i % fixtures.length];
        return { id: `00000000-0000-4000-8000-${String(i + 1).padStart(12, '0')}`, position: i + 1, prompt: f.prompt, images: f.images,
            options: f.options.map((text, index) => ({ position: index + 1, text })) };
    });
}
export function diagram(name: string): string {
    const tall = name === 'tall';
    const paired = name.startsWith('pair');
    const height = tall ? 600 : 230;
    return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 ${height}"><rect width="640" height="${height}" fill="#eef4f9"/><rect x="${tall ? 210 : 0}" y="${tall ? 0 : 65}" width="${tall ? 220 : 640}" height="${tall ? height : 130}" fill="#c6d1dc"/><path d="${tall ? 'M320 0V600' : 'M0 130H640'}" stroke="white" stroke-width="4" stroke-dasharray="24 20"/>${!tall && !paired ? '<path d="M440 65v130M462 65v130M484 65v130M506 65v130" stroke="white" stroke-width="12"/>' : ''}<rect x="${tall ? 350 : 110}" y="${tall ? 220 : 85}" width="${tall ? 42 : 78}" height="${tall ? 90 : 42}" rx="10" fill="#164d88"/>${paired ? `<rect x="${name === 'pair-a' ? 420 : 230}" y="85" width="78" height="42" rx="10" fill="#62798f"/>` : ''}<text x="24" y="32" font-family="sans-serif" font-size="18" fill="#486178">${name === 'pair-a' ? 'А' : name === 'pair-b' ? 'Б' : 'Умовна схема'}</text></svg>`;
}
