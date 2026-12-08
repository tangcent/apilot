package com.example.trailing

import org.springframework.web.bind.annotation.GetMapping

/** Endpoints every controller of the catalog has. */
abstract class BaseController<T,> {
    /** The first item. */
    @GetMapping("/first")
    fun first(): T? = null
}

/** A page of items. */
class Page<T,>(
    /** The items of the page. */
    val items: List<T>,
)

/** A tag. */
class Tag(
    /** The name of the tag. */
    val name: String,
    /** The labels of the tag, by language. */
    val labels: Map<String, String,>? = null,
)

/** The setting of a tag. */
class TagSetting {
    /** The value of the setting. */
    var value: String? = null

    /** Who may read the setting. */
    var readers: Set<
        String,
    > = setOf()
}

/** A query for tags. */
class TagQuery(
    /** The names to match. */
    val names: List<String,>,
    /** The ranges to match, by field. */
    val ranges: Map<String, Pair<Int, Int,>,>,
)

/** A value of any type. */
class Wrapper<
    T,
>(
    /** The value. */
    val value: T,
)

/** Where a tag comes from. */
class TagOrigin(
    /** The source of the tag. */
    val source: String,
)

/** How tags are laid out. */
class TagLayout(
    /** The number of columns. */
    val columns: Int,
)

/** Tags grouped by name. */
typealias TagsByName = Map<String, List<Tag,>,>

class Assembler<T,>
